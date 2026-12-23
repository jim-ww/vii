// Package docker adds Dockerfiles and compose files with their language
// servers.
package docker

import (
	"github.com/jim-ww/vii/editor"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/yaml"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	Dockerfile, Compose *lsp.Server
}

// Defaults returns docker-langserver and docker-compose-langserver from
// PATH.
func Defaults() Config {
	return Config{
		Dockerfile: &lsp.Server{Name: "docker", Command: []string{"docker-langserver", "--stdio"}, Languages: []string{"dockerfile"}, Roots: []string{".git"}},
		Compose:    &lsp.Server{Name: "compose", Command: []string{"docker-compose-langserver", "--stdio"}, Languages: []string{"dockercompose"}, Roots: []string{".git"}, LanguageID: map[string]string{"dockercompose": "dockercompose"}},
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("docker", kit.Parts{
		Languages: []string{"dockerfile", "dockercompose"},
		Servers:   []*lsp.Server{c.Dockerfile, c.Compose},
	})
}
