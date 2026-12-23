package editor

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/text"
)

func TestSaveHooks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fsys := memFS{"a.txt": []byte("hello  \n")}
		e := openTest(t, fsys, "a.txt")
		// A formatter running in the background.
		e.AddSaveHook("upper", func(c *Context, b *Buffer, done func()) {
			Go(c, TaskOptions{Name: "upper", Buffer: b}, func(ctx context.Context, t text.Text) (string, error) {
				time.Sleep(10 * time.Millisecond)
				return strings.ToUpper(t.String()), nil
			}, func(c *Context, s string, err error) {
				b.Replace(0, b.Text().Size(), []byte(s))
				done()
			})
		})
		// A synchronous hook trimming trailing blanks.
		e.AddSaveHook("trim", func(c *Context, b *Buffer, done func()) {
			s := b.Text().String()
			trimmed := strings.ReplaceAll(s, "  \n", "\n")
			if trimmed != s {
				b.Replace(0, b.Text().Size(), []byte(trimmed))
			}
			done()
		})
		typeKeys(t, e, ":wq<CR>")
		if e.Quitting() {
			t.Fatal("quit before the hooks finished")
		}
		typeKeys(t, e, "x") // held until the save is done
		time.Sleep(20 * time.Millisecond)
		settle(e)
		if got := string(fsys["a.txt"]); got != "HELLO\n" {
			t.Fatalf("saved %q", got)
		}
		if !e.Quitting() {
			t.Fatal(":wq did not quit after saving")
		}
	})
}

func TestSaveHookTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fsys := memFS{"a.txt": []byte("a\n")}
		e := openTest(t, fsys, "a.txt")
		e.AddSaveHook("stuck", func(c *Context, b *Buffer, done func()) {})
		typeKeys(t, e, "x:w<CR>")
		time.Sleep(e.SaveHookTimeout + time.Second)
		settle(e)
		if got := string(fsys["a.txt"]); got != "\n" || !strings.Contains(e.Message(), "timed out") {
			t.Fatalf("saved %q, msg %q", got, e.Message())
		}
		// Input works again.
		typeKeys(t, e, "ix<Esc>")
		if e.Window().Buffer().Text().String() != "x\n" {
			t.Fatal("input still held after the timeout")
		}
	})
}
