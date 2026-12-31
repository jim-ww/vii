package highlight

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestPartStart(t *testing.T) {
	long := strings.Repeat(`{"a":"b, c"},`, 10000)
	for _, tt := range []struct {
		name, src  string
		off, limit int64
		want       int64
	}{
		{"line start", "one\ntwo\n", 5, 7, 4},
		{"far line start", long, 65005, 65100, 65012},
		{"no separator", strings.Repeat("x", 50000), 40000, 40100, 40000},
	} {
		if got := partStart(text.FromBytes([]byte(tt.src)), tt.off, tt.limit); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}
