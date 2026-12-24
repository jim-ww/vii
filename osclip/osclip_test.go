package osclip

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	c := &Clipboard{
		Copy:  []string{script(t, dir, "copy", "cat > "+store)},
		Paste: []string{script(t, dir, "paste", "cat "+store)},
	}
	want := "line\n\xff bytes"
	if err := c.Write([]byte(want)); err != nil {
		t.Fatal(err)
	}
	got, err := c.Read()
	if err != nil || string(got) != want {
		t.Fatalf("Read = %q, %v", got, err)
	}
}

func TestError(t *testing.T) {
	dir := t.TempDir()
	c := &Clipboard{Paste: []string{script(t, dir, "paste", "echo 'no display' >&2; exit 1")}}
	_, err := c.Read()
	if err == nil || !strings.Contains(err.Error(), "no display") {
		t.Fatalf("err = %v", err)
	}
}

// TestWriteInBackground checks Write returns before the copy command
// ends, a Read meanwhile sees the new text, and Close waits for it.
func TestWriteInBackground(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	c := &Clipboard{
		Copy:  []string{script(t, dir, "copy", "sleep 0.3; cat > "+store)},
		Paste: []string{script(t, dir, "paste", "cat "+store)},
	}
	start := time.Now()
	c.Write([]byte("one"))
	c.Write([]byte("two"))
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("Write took %v", d)
	}
	if got, _ := c.Read(); string(got) != "two" {
		t.Fatalf("Read during the write = %q", got)
	}
	c.Close()
	if got, _ := os.ReadFile(store); string(got) != "two" {
		t.Fatalf("after Close the clipboard has %q", got)
	}
}

// TestWatch checks reads come from the cache while nothing changed, and
// see a change once the watcher reports it.
func TestWatch(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	events := filepath.Join(dir, "events")
	os.WriteFile(store, []byte("a"), 0o644)
	os.WriteFile(events, nil, 0o644)
	reads := filepath.Join(dir, "reads")
	c := &Clipboard{
		Copy:  []string{script(t, dir, "copy", "cat > "+store+"; echo >> "+events)},
		Paste: []string{script(t, dir, "paste", "echo >> "+reads+"; cat "+store)},
		Watch: []string{script(t, dir, "watch", "tail -f "+events)},
	}
	c.Start()
	defer c.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if got, _ := c.Read(); string(got) == "a" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never read a")
		}
	}
	time.Sleep(100 * time.Millisecond)
	before, _ := os.ReadFile(reads)
	for range 20 {
		c.Read()
	}
	if after, _ := os.ReadFile(reads); len(after) != len(before) {
		t.Fatalf("reads ran the paste command: %d more", len(after)-len(before))
	}
	// Someone else copies.
	os.WriteFile(store, []byte("b"), 0o644)
	f, _ := os.OpenFile(events, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("\n")
	f.Close()
	for {
		if got, _ := c.Read(); string(got) == "b" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("change never seen")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
