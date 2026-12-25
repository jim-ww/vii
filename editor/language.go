package editor

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/jim-ww/vii/text"
)

// Language describes a file type. A language package defines the basics;
// other packages contribute servers, formatters and linters.
type Language struct {
	Name string
	// Detection, tried in order: exact file names, extensions (with the
	// dot), then the interpreter named on a #! first line.
	Filenames  []string
	Extensions []string
	Shebangs   []string
	// Comment is the line comment prefix ("//", "#"); Block comments
	// are {open, close} for languages without line comments.
	Comment string
	Block   [2]string
	// Indent is the default indentation unit; detected indentation and
	// .editorconfig take precedence.
	Indent string
	// TabWidth is the display width of tabs (TabWidth if 0).
	TabWidth int
}

// Contribution adds something to buffers of some languages: a language
// server, a formatter, a linter, save hooks.
type Contribution struct {
	// Name identifies it in :attached and messages.
	Name string
	// Languages it applies to; empty means every language.
	Languages []string
	// When, if set, decides per buffer (e.g. only in projects using
	// tailwind).
	When func(b *Buffer) bool
	// Attach runs when the contribution applies to a buffer: on open,
	// and when the buffer's language changes.
	Attach func(c *Context, b *Buffer)
	// Health, if set, describes its state for b in :health (running,
	// tool missing, last error).
	Health func(c *Context, b *Buffer) string
}

type contribution struct {
	Contribution
	source string
}

// AddLanguage registers a language. A language registered again by name
// replaces the earlier one (main.go may refine a package's language).
func (e *Editor) AddLanguage(l *Language) {
	defer func() {
		// Buffers opened before their language existed get it now.
		for _, b := range e.buffers {
			if b.lang == nil {
				e.detect(b)
				if b.Indent == "" && b.lang != nil {
					b.Indent = b.lang.Indent
				}
			}
		}
	}()
	for i, x := range e.languages {
		if x.Name == l.Name {
			e.languages[i] = l
			return
		}
	}
	e.languages = append(e.languages, l)
}

// Language returns a registered language by name.
func (e *Editor) Language(name string) *Language {
	for _, l := range e.languages {
		if l.Name == name {
			return l
		}
	}
	return nil
}

// Contribute registers a contribution. It is attached to matching open
// buffers right away and to buffers opened later.
func (e *Editor) Contribute(c Contribution) {
	e.contributions = append(e.contributions, &contribution{c, sourceName(e.installing)})
	for _, b := range e.buffers {
		e.attach(b)
	}
}

// DetectLanguage returns the language for a path and its first bytes.
func (e *Editor) DetectLanguage(path string, head []byte) *Language {
	base := filepath.Base(path)
	for _, l := range e.languages {
		if slices.Contains(l.Filenames, base) {
			return l
		}
	}
	// The longest matching extension wins, so ".md.age" beats ".age".
	lower := strings.ToLower(base)
	var best *Language
	bestLen := 0
	for _, l := range e.languages {
		for _, ext := range l.Extensions {
			if len(ext) > bestLen && len(ext) < len(lower) && strings.HasSuffix(lower, ext) {
				best, bestLen = l, len(ext)
			}
		}
	}
	if best != nil {
		return best
	}
	if bytes.HasPrefix(head, []byte("#!")) {
		line := string(head[2:])
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			interp := filepath.Base(fields[0])
			if interp == "env" && len(fields) > 1 {
				interp = fields[1]
			}
			for _, l := range e.languages {
				for _, s := range l.Shebangs {
					if interp == s || strings.HasPrefix(interp, s) {
						return l
					}
				}
			}
		}
	}
	return nil
}

// Language returns the buffer's language, or nil.
func (b *Buffer) Language() *Language { return b.lang }

// Attached lists the contributions attached to the buffer and their
// sources.
func (b *Buffer) Attached() []string { return b.attached }

// Detect sets b's language again from its path and content (after the
// path changed).
func (e *Editor) Detect(b *Buffer) { e.detect(b) }

// detect sets b's language from its path and content and attaches
// contributions.
func (e *Editor) detect(b *Buffer) {
	head, _ := b.Text().Bytes(0, min(b.Text().Size(), 256))
	e.setLanguage(b, e.DetectLanguage(b.Path, head))
}

// setLanguage sets b's language and attaches contributions.
func (e *Editor) setLanguage(b *Buffer, lang *Language) {
	changed := lang != b.lang
	if changed || b.attached == nil {
		b.lang = lang
		b.attached = []string{}
		b.attachedSet = map[*contribution]bool{}
	}
	e.attach(b)
	if changed {
		e.emit(LanguageChanged{b})
	}
}

// Reattach runs b's contributions again (after a server restart).
func (e *Editor) Reattach(b *Buffer) {
	b.attached = []string{}
	b.attachedSet = map[*contribution]bool{}
	e.attach(b)
}

// attach runs the contributions that apply to b and are not attached yet.
func (e *Editor) attach(b *Buffer) {
	if b.attachedSet == nil {
		return // language not detected yet
	}
	for _, c := range e.contributions {
		if b.attachedSet[c] || !c.applies(b) {
			continue
		}
		b.attachedSet[c] = true
		b.attached = append(b.attached, fmt.Sprintf("%s (%s)", c.Name, c.source))
		if c.Attach != nil {
			src := e.installing
			e.installing = c.source
			c.Attach(e.ctx(), b)
			e.installing = src
		}
	}
}

func (c *contribution) applies(b *Buffer) bool {
	if len(c.Languages) > 0 && (b.lang == nil || !slices.Contains(c.Languages, b.lang.Name)) {
		return false
	}
	return c.When == nil || c.When(b)
}

// BufferChanged is emitted after every change to a buffer, with the text
// before and after and the edits between them (in order).
type BufferChanged struct {
	Buffer   *Buffer
	Old, New text.Text
	Edits    []text.Edit
}

func (BufferChanged) editorEvent() {}

// Typed returns the byte inserted when the change is one byte typed in
// insert mode into the current buffer (completion triggers).
func (ev BufferChanged) Typed(c *Context) (byte, bool) {
	if ev.Buffer != c.Buffer() || !c.InInsert() || len(ev.Edits) != 1 || ev.Edits[0].Ins != 1 || ev.Edits[0].Del != 0 {
		return 0, false
	}
	b, err := ev.New.Bytes(ev.Edits[0].Off, 1)
	if err != nil || len(b) == 0 {
		return 0, false
	}
	return b[0], true
}

// IsWordRune reports whether r is part of a word: a letter, digit or _.
func IsWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// BufferCommitted is emitted when a buffer's changes become an undo
// state (after a command, an insert session…), with their edits in
// order; undo and redo don't emit it.
type BufferCommitted struct {
	Buffer *Buffer
	Edits  []text.Edit
}

func (BufferCommitted) editorEvent() {}
