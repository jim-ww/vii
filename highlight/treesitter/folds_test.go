//go:build cgo

package treesitter_test

import (
	"slices"
	"testing"

	"github.com/jim-ww/vii/editor"
	. "github.com/jim-ww/vii/highlight/treesitter"
)

func TestFoldQueries(t *testing.T) {
	for _, lang := range Languages() {
		ok, err := FoldQuery(lang)
		if err != nil {
			t.Errorf("%s: %v", lang, err)
		}
		if !ok && lang != "svelte" && lang != "templ" {
			t.Errorf("%s: no fold query", lang)
		}
	}
}

func TestFindFolds(t *testing.T) {
	got, err := FindFolds("go", "package p\n\nfunc f() {\n\tif x {\n\t\ty()\n\t}\n}\n\nvar a = 1\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []editor.LineRange{{First: 2, Last: 6}, {First: 3, Last: 5}}
	if !slices.Equal(got, want) {
		t.Fatalf("folds %v, want %v", got, want)
	}
}
