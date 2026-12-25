package term

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func keyEvents(s string) []tcell.Event {
	var evs []tcell.Event
	for _, r := range s {
		switch r {
		case '\n':
			evs = append(evs, tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		default:
			evs = append(evs, tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
	}
	return evs
}

func TestUnbracketedPaste(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	r := &runner{e: e}
	pasted := strings.Repeat("line with \\ and :q and dd\n", 3)
	q := make(chan tcell.Event)
	r.handleBatch(keyEvents(pasted), q)
	if got := e.Window().Buffer().Text().String(); got != pasted {
		t.Fatalf("burst not pasted: %q", got)
	}
	if e.Quitting() {
		t.Fatal("pasted text ran as commands")
	}
	// A held key stays keys; few keys stay keys.
	e2 := editor.New(editor.NewBuffer("", text.FromBytes([]byte(strings.Repeat("x\n", 50)))))
	r2 := &runner{e: e2}
	r2.handleBatch(keyEvents(strings.Repeat("j", 40)), q)
	r2.handleBatch(keyEvents("dd"), q)
	if got := e2.Window().Buffer().Text().String(); got != strings.Repeat("x\n", 49) {
		t.Fatalf("keys: %d bytes left", len(got))
	}
}

// A paste arriving in chunks is one paste: separate ones would reorder
// text in normal mode.
func TestUnbracketedPasteChunks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
		r := &runner{e: e}
		pasted := strings.Repeat("some pasted words\n", 8)
		evs := keyEvents(pasted)
		q := make(chan tcell.Event)
		go func() {
			for i, ev := range evs[64:] {
				if i%32 == 0 {
					time.Sleep(20 * time.Millisecond)
				}
				q <- ev
			}
		}()
		r.handleBatch(evs[:64], q)
		if got := e.Window().Buffer().Text().String(); got != pasted {
			t.Fatalf("got %q", got)
		}
	})
}
