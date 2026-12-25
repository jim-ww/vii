package editor

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/jim-ww/vii/text"
)

// Background work. One goroutine (the main loop) owns all editor state.
// Work runs on other goroutines with an immutable text snapshot, and its
// results come back as callbacks run on the main loop. The primitives
// below handle cancellation, staleness, timeouts and panics in one place.

// Policy decides what happens to a task's result when its buffer changed
// while it ran.
type Policy uint8

const (
	// Rebase delivers the result anyway; positions in it should be
	// carried by marks (diagnostics, symbols).
	Rebase Policy = iota
	// DiscardIfChanged drops the result if the buffer changed
	// (formatter output, completion lists).
	DiscardIfChanged
	// BlockEdits holds back input until the task is done or times out
	// (format on save).
	BlockEdits
)

// TaskOptions configure Go and Stream.
type TaskOptions struct {
	// Name identifies the task in the task list and in messages.
	Name string
	// Source is the package running it. A panic disables the source
	// for the session.
	Source string
	// Buffer is the buffer whose snapshot the work gets. Its tasks are
	// cancelled when it closes.
	Buffer *Buffer
	// Key: starting a task with the same Buffer and Key cancels the
	// running one (a newer completion request replaces the older).
	Key    string
	Policy Policy
	// Timeout bounds the work; zero means Editor.TaskTimeout, negative
	// means none (a language server running for the whole session).
	Timeout time.Duration
}

// TaskInfo describes a running task.
type TaskInfo struct {
	Name, Source string
	Started      time.Time
}

type task struct {
	opts    TaskOptions
	cancel  context.CancelFunc
	started time.Time
	version uint64
}

// loop is the main-loop side of background work.
type loop struct {
	mu    sync.Mutex
	queue []posted
	wake  chan struct{}

	// main-loop only
	running  []*task
	disabled map[string]error
	held     []Input // input held back by BlockEdits tasks
	debounce map[string]*debounced
}

type posted struct {
	name, source string
	fn           func(c *Context)
}

type debounced struct {
	timer *time.Timer
	gen   int
}

func (l *loop) init() {
	l.wake = make(chan struct{}, 1)
	l.disabled = make(map[string]error)
	l.debounce = make(map[string]*debounced)
}

// post queues fn to run on the main loop. Safe from any goroutine.
func (e *Editor) post(name, source string, fn func(c *Context)) {
	e.loop.mu.Lock()
	e.loop.queue = append(e.loop.queue, posted{name, source, fn})
	e.loop.mu.Unlock()
	select {
	case e.loop.wake <- struct{}{}:
	default:
	}
}

// Post runs fn on the main loop, from any goroutine (a picker Source
// asking something only the main loop can, such as a language server).
// It runs isolated like a task's callback: a panic becomes a message.
func (e *Editor) Post(name string, fn func(c *Context)) { e.post(name, "post", fn) }

// Wake is signalled when callbacks are waiting for RunPosted. The
// terminal shell selects on it alongside input.
func (e *Editor) Wake() <-chan struct{} { return e.loop.wake }

// RunPosted runs the callbacks queued by background work. Input has
// priority: the shell handles pending input first.
func (e *Editor) RunPosted() {
	e.loop.mu.Lock()
	q := e.loop.queue
	e.loop.queue = nil
	e.loop.mu.Unlock()
	for _, p := range q {
		e.runCallback(p.name, p.source, p.fn)
	}
	if !e.blocked() && len(e.loop.held) > 0 {
		held := e.loop.held
		e.loop.held = nil
		for _, in := range held {
			e.Handle(in)
		}
	}
}

// runCallback runs a callback on the main loop, timing it against
// CallbackBudget and recovering from panics.
func (e *Editor) runCallback(name, source string, fn func(c *Context)) {
	if err := e.loop.disabled[source]; err != nil && source != "" {
		return
	}
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			e.disable(source, fmt.Errorf("panic in %s: %v\n%s", name, r, debug.Stack()))
		}
		if d := time.Since(start); e.CallbackBudget > 0 && d > e.CallbackBudget {
			e.msg = fmt.Sprintf("slow: %s took %v", name, d.Round(time.Millisecond))
		}
	}()
	fn(e.ctx())
	e.afterCallback()
}

// afterCallback makes a callback's edits undoable steps without touching
// a command the user is typing; edits during the user's insert session
// join it.
func (e *Editor) afterCallback() {
	for _, b := range e.buffers {
		if b == e.win.buf && e.inserting() {
			continue
		}
		b.Commit()
	}
	if e.mode == e.Normal && e.op == nil && len(e.seq) == 0 {
		e.clampCursors()
	}
}

// disable stops a source after a panic and reports it.
func (e *Editor) disable(source string, err error) {
	if source == "" {
		source = "(unnamed)"
	}
	e.loop.disabled[source] = err
	for _, t := range slices.Clone(e.loop.running) {
		if t.opts.Source == source {
			e.stop(t)
		}
	}
	e.msg = fmt.Sprintf("%s disabled: %v", source, firstLine(err.Error()))
}

func firstLine(s string) string {
	for i, c := range s {
		if c == '\n' {
			return s[:i]
		}
	}
	return s
}

// Disabled returns the error that disabled a source, if any.
func (e *Editor) Disabled(source string) error { return e.loop.disabled[source] }

// Tasks lists the running tasks.
func (e *Editor) Tasks() []TaskInfo {
	var out []TaskInfo
	for _, t := range e.loop.running {
		out = append(out, TaskInfo{t.opts.Name, t.opts.Source, t.started})
	}
	return out
}

func (e *Editor) blocked() bool {
	if e.saving > 0 {
		return true
	}
	for _, t := range e.loop.running {
		if t.opts.Policy == BlockEdits {
			return true
		}
	}
	return false
}

// start registers a task, cancelling one it replaces, and returns its
// context and snapshot.
func (e *Editor) start(o TaskOptions) (*task, context.Context, text.Text, error) {
	if err := e.loop.disabled[o.Source]; err != nil && o.Source != "" {
		return nil, nil, text.Text{}, fmt.Errorf("%s is disabled", o.Source)
	}
	if o.Key != "" {
		for _, t := range slices.Clone(e.loop.running) {
			if t.opts.Key == o.Key && t.opts.Buffer == o.Buffer {
				e.stop(t)
			}
		}
	}
	timeout := o.Timeout
	switch {
	case timeout == 0:
		timeout = e.TaskTimeout
	case timeout < 0:
		timeout = 0
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	t := &task{opts: o, cancel: cancel, started: time.Now()}
	var snap text.Text
	if o.Buffer != nil {
		snap = o.Buffer.Text()
		t.version = o.Buffer.Version()
	}
	e.loop.running = append(e.loop.running, t)
	return t, ctx, snap, nil
}

// stop cancels a task and forgets it; its result will be dropped.
func (e *Editor) stop(t *task) {
	t.cancel()
	e.loop.running = slices.DeleteFunc(e.loop.running, func(x *task) bool { return x == t })
}

func (e *Editor) isRunning(t *task) bool { return slices.Contains(e.loop.running, t) }

// deliverable reports whether a finished task's result should reach its
// callback.
func (e *Editor) deliverable(t *task) bool {
	if !e.isRunning(t) {
		return false // cancelled or replaced
	}
	return t.opts.Policy != DiscardIfChanged || t.opts.Buffer == nil || t.opts.Buffer.Version() == t.version
}

// cancelBufferTasks stops the tasks of a closed buffer.
func (e *Editor) cancelBufferTasks(b *Buffer) {
	for _, t := range slices.Clone(e.loop.running) {
		if t.opts.Buffer == b {
			e.stop(t)
		}
	}
}

// Go runs work in the background with a snapshot of o.Buffer, then done
// on the main loop with its result. done is not called when the task was
// cancelled or replaced, or when its policy discards the result; it gets
// context.DeadlineExceeded on timeout and an error after a panic.
func Go[T any](c *Context, o TaskOptions, work func(ctx context.Context, t text.Text) (T, error), done func(c *Context, v T, err error)) {
	e := c.e
	t, ctx, snap, err := e.start(o)
	if err != nil {
		var zero T
		done(c, zero, err)
		return
	}
	go func() {
		v, err := runWork(o, func() (T, error) { return work(ctx, snap) })
		if ctx.Err() == context.DeadlineExceeded && err == nil {
			err = ctx.Err()
		}
		e.post(o.Name, o.Source, func(c *Context) {
			var perr *workPanic
			if errors.As(err, &perr) {
				e.stop(t)
				e.disable(o.Source, err)
				return
			}
			if !e.deliverable(t) {
				return
			}
			e.stop(t)
			done(c, v, err)
		})
	}()
}

// Stream runs run in the background; each value it emits reaches on, on
// the main loop, in order, until the stream ends or is cancelled. done
// (if not nil) gets the final error, like Go.
func Stream[T any](c *Context, o TaskOptions, run func(ctx context.Context, emit func(T)) error, on func(c *Context, v T), done func(c *Context, err error)) {
	e := c.e
	t, ctx, _, err := e.start(o)
	if err != nil {
		if done != nil {
			done(c, err)
		}
		return
	}
	go func() {
		emit := func(v T) {
			if ctx.Err() != nil {
				return
			}
			e.post(o.Name, o.Source, func(c *Context) {
				if e.isRunning(t) {
					on(c, v)
				}
			})
		}
		_, err := runWork(o, func() (struct{}, error) { return struct{}{}, run(ctx, emit) })
		e.post(o.Name, o.Source, func(c *Context) {
			var perr *workPanic
			if errors.As(err, &perr) {
				e.stop(t)
				e.disable(o.Source, err)
				return
			}
			if !e.isRunning(t) {
				return
			}
			e.stop(t)
			if done != nil {
				done(c, err)
			}
		})
	}()
}

type workPanic struct{ msg string }

func (p *workPanic) Error() string { return p.msg }

// runWork calls f, turning a panic into an error.
func runWork[T any](o TaskOptions, f func() (T, error)) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &workPanic{fmt.Sprintf("panic in %s: %v\n%s", o.Name, r, debug.Stack())}
		}
	}()
	return f()
}

// Debounce runs fn on the main loop after d has passed without another
// Debounce call with the same key (lint after typing stops).
func (c *Context) Debounce(key string, d time.Duration, fn func(c *Context)) {
	e := c.e
	db := e.loop.debounce[key]
	if db == nil {
		db = &debounced{}
		e.loop.debounce[key] = db
	}
	if db.timer != nil {
		db.timer.Stop()
	}
	db.gen++
	gen := db.gen
	db.timer = time.AfterFunc(d, func() {
		e.post("debounce "+key, "", func(c *Context) {
			if db.gen == gen {
				db.timer = nil
				fn(c)
			}
		})
	})
}
