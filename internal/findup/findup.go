// Package findup finds the nearest directory holding a marker file.
package findup

import (
	"os"
	"path/filepath"
)

// Dir returns the nearest directory from dir upwards holding one of
// markers.
func Dir(dir string, markers ...string) (string, bool) {
	for d := dir; ; d = filepath.Dir(d) {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return d, true
			}
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}
