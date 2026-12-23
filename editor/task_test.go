package editor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/text"
)

// settle waits for background goroutines to block, then runs callbacks.
func settle(e *Editor) {
	synctest.Wait()
	e.RunPosted()
}

func ctxOf(e *Editor) *Context { return e.ctx() }

func TestGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|hello")
		var got string
		Go(ctxOf(e), TaskOptions{Name: "upper", Buffer: e.Window().Buffer()},
			func(ctx context.Context, tx text.Text) (string, error) {
				return strings.ToUpper(tx.String()), nil
			},
			func(c *Context, v string, err error) { got = v })
		if len(e.Tasks()) != 1 {
			t.Fatalf("tasks %v", e.Tasks())
		}
		settle(e)
		if got != "HELLO" || len(e.Tasks()) != 0 {
			t.Fatalf("got %q, %d tasks", got, len(e.Tasks()))
		}
	})
}

// The snapshot is the text at start, even if the buffer changes.
func TestGoSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|abc")
		release := make(chan struct{})
		var got string
		Go(ctxOf(e), TaskOptions{Name: "snap", Buffer: e.Window().Buffer()},
			func(ctx context.Context, tx text.Text) (string, error) {
				<-release
				return tx.String(), nil
			},
			func(c *Context, v string, err error) { got = v })
		typeKeys(t, e, "x")
		close(release)
		settle(e)
		if got != "abc" {
			t.Fatalf("snapshot %q", got)
		}
	})
}

func TestDiscardIfChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|abc")
		release := make(chan struct{})
		called := false
		Go(ctxOf(e), TaskOptions{Name: "fmt", Buffer: e.Window().Buffer(), Policy: DiscardIfChanged},
			func(ctx context.Context, tx text.Text) (int, error) { <-release; return 1, nil },
			func(c *Context, v int, err error) { called = true })
		typeKeys(t, e, "x")
		close(release)
		settle(e)
		if called {
			t.Fatal("stale result delivered")
		}
	})
}

func TestKeyReplaces(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|abc")
		b := e.Window().Buffer()
		var got []int
		for i := range 3 {
			Go(ctxOf(e), TaskOptions{Name: "complete", Buffer: b, Key: "complete"},
				func(ctx context.Context, tx text.Text) (int, error) {
					<-ctx.Done() // only finishes when cancelled
					return i, ctx.Err()
				},
				func(c *Context, v int, err error) { got = append(got, v) })
		}
		if n := len(e.Tasks()); n != 1 {
			t.Fatalf("%d tasks running, want 1", n)
		}
		e.stop(e.loop.running[0])
		settle(e)
		if len(got) != 0 {
			t.Fatalf("cancelled tasks delivered %v", got)
		}
	})
}

func TestBufferCloseCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fsys := memFS{"a": []byte("a"), "b": []byte("b")}
		e := openTest(t, fsys, "a")
		typeKeys(t, e, ":e b<CR>")
		b := e.Window().Buffer()
		cancelled := false
		Go(ctxOf(e), TaskOptions{Name: "lint", Buffer: b},
			func(ctx context.Context, tx text.Text) (int, error) {
				<-ctx.Done()
				cancelled = true
				return 0, ctx.Err()
			},
			func(c *Context, v int, err error) { t.Error("closed buffer's task delivered") })
		typeKeys(t, e, ":bd<CR>")
		settle(e)
		if !cancelled {
			t.Fatal("task not cancelled")
		}
	})
}

func TestTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a")
		var got error
		Go(ctxOf(e), TaskOptions{Name: "slow", Timeout: time.Second},
			func(ctx context.Context, tx text.Text) (int, error) {
				<-ctx.Done()
				return 0, nil
			},
			func(c *Context, v int, err error) { got = err })
		time.Sleep(2 * time.Second)
		settle(e)
		if !errors.Is(got, context.DeadlineExceeded) {
			t.Fatalf("err %v", got)
		}
	})
}

func TestPanicDisablesSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a")
		Go(ctxOf(e), TaskOptions{Name: "bad", Source: "pkg"},
			func(ctx context.Context, tx text.Text) (int, error) { panic("boom") },
			func(c *Context, v int, err error) { t.Error("panicked task delivered") })
		settle(e)
		if e.Disabled("pkg") == nil || !strings.Contains(e.Message(), "pkg disabled: panic in bad: boom") {
			t.Fatalf("disabled %v, msg %q", e.Disabled("pkg"), e.Message())
		}
		var err error
		Go(ctxOf(e), TaskOptions{Name: "again", Source: "pkg"},
			func(ctx context.Context, tx text.Text) (int, error) { return 1, nil },
			func(c *Context, v int, e error) { err = e })
		if err == nil {
			t.Fatal("disabled source started a task")
		}
		// The editor keeps working.
		typeKeys(t, e, "x")
		if e.Window().Buffer().Text().String() != "" {
			t.Fatal("editing broken after panic")
		}
	})
}

func TestCallbackPanicAndWatchdog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a")
		Go(ctxOf(e), TaskOptions{Name: "cb", Source: "pkg2"},
			func(ctx context.Context, tx text.Text) (int, error) { return 1, nil },
			func(c *Context, v int, err error) { panic("in callback") })
		settle(e)
		if e.Disabled("pkg2") == nil {
			t.Fatal("callback panic did not disable the source")
		}
		Go(ctxOf(e), TaskOptions{Name: "slowcb"},
			func(ctx context.Context, tx text.Text) (int, error) { return 1, nil },
			func(c *Context, v int, err error) { time.Sleep(time.Second) })
		settle(e)
		if !strings.Contains(e.Message(), "slow: slowcb took 1s") {
			t.Fatalf("watchdog message %q", e.Message())
		}
	})
}

func TestStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a")
		var got []int
		var end error = errors.New("not done")
		Stream(ctxOf(e), TaskOptions{Name: "watch"},
			func(ctx context.Context, emit func(int)) error {
				for i := range 3 {
					emit(i)
				}
				return nil
			},
			func(c *Context, v int) { got = append(got, v) },
			func(c *Context, err error) { end = err })
		settle(e)
		if len(got) != 3 || got[2] != 2 || end != nil {
			t.Fatalf("got %v, end %v", got, end)
		}
	})
}

func TestDebounce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a")
		runs := 0
		for range 5 {
			ctxOf(e).Debounce("lint", 100*time.Millisecond, func(c *Context) { runs++ })
			time.Sleep(50 * time.Millisecond)
			settle(e)
		}
		if runs != 0 {
			t.Fatalf("ran %d times while still typing", runs)
		}
		time.Sleep(200 * time.Millisecond)
		settle(e)
		if runs != 1 {
			t.Fatalf("ran %d times, want 1", runs)
		}
	})
}

func TestBlockEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|abc")
		release := make(chan struct{})
		Go(ctxOf(e), TaskOptions{Name: "format", Buffer: e.Window().Buffer(), Policy: BlockEdits},
			func(ctx context.Context, tx text.Text) (string, error) { <-release; return "ABC", nil },
			func(c *Context, v string, err error) {
				c.Buffer().Replace(0, c.Text().Size(), []byte(v))
			})
		typeKeys(t, e, "x") // held back
		if e.Window().Buffer().Text().String() != "abc" {
			t.Fatal("input not held during a blocking task")
		}
		close(release)
		settle(e)
		// The formatted text arrives first; replacing the whole text
		// moved the cursor to its end, where the held x then deletes.
		if got := e.Window().Buffer().Text().String(); got != "AB" {
			t.Fatalf("got %q, want formatted text then the held x", got)
		}
	})
}

// A callback must not break a command being typed.
func TestCallbackKeepsPendingCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|a b")
		typeKeys(t, e, "d")
		Go(ctxOf(e), TaskOptions{Name: "noop"},
			func(ctx context.Context, tx text.Text) (int, error) { return 0, nil },
			func(c *Context, v int, err error) {})
		settle(e)
		typeKeys(t, e, "w")
		if got := formatState(e); got != "|b" {
			t.Fatalf("got %q", got)
		}
	})
}
