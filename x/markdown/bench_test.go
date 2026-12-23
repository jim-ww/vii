package markdown

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

func BenchmarkScan(b *testing.B) {
	unit := "# Title\n\nSome *text* with `code` and [a link](x).\n\n| a | b |\n|---|---|\n| `x` | **y** |\n\n```go\nfunc f() {}\n```\n"
	for _, size := range []int{100 << 10, 1 << 20} {
		src := strings.Repeat(unit, size/len(unit))
		t := text.FromBytes([]byte(src))
		b.Run(strings.TrimSpace(strings.Repeat(" ", 0))+map[int]string{100 << 10: "100KB", 1 << 20: "1MB"}[size], func(b *testing.B) {
			for range b.N {
				scanFences(t, 1)
			}
		})
	}
}
