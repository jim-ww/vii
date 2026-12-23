// Package toolout turns external tools' error output into messages.
package toolout

import (
	"path/filepath"
	"regexp"
	"strings"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// codeFrame matches lines of source excerpts in error messages: "  |",
// "2 | code", "> 1 │ code", "  ^^^"; hint matches biome's "i …" notes.
var (
	codeFrame = regexp.MustCompile(`^\s*>?\s*(\d+\s*)?[|│]|^\s*[\^~]+\s*$`)
	hint      = regexp.MustCompile(`^i\s`)
	rule      = regexp.MustCompile(`\s*[━─]{3,}\s*`)
)

// Summary makes a one-line message of a tool's error output for the file
// at path: color codes, rules, source excerpts and hints are dropped,
// warnings too when there is more, the file is named by its base name,
// and the rest is joined.
func Summary(out, path string) string {
	out = ansi.ReplaceAllString(out, "")
	if path != "" {
		out = strings.ReplaceAll(out, path, filepath.Base(path))
	}
	var lines, warnings []string
	for l := range strings.SplitSeq(out, "\n") {
		l = strings.TrimSpace(rule.ReplaceAllString(l, " "))
		switch {
		case l == "" || codeFrame.MatchString(l) || hint.MatchString(l):
		case strings.HasPrefix(strings.ToLower(l), "warning"):
			warnings = append(warnings, l)
		default:
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		lines = warnings
	}
	msg := strings.Join(lines, " ")
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300]) + "…"
	}
	return msg
}
