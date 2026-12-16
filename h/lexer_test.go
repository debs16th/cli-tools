package main

import (
	"testing"

	"github.com/alecthomas/chroma/v2/lexers"
)

// The memoised matcher must pick exactly the lexer chroma itself would.
func TestMatchLexerAgreesWithChroma(t *testing.T) {
	names := []string{
		"main.go", "x_test.go", "a.py", "Makefile", "Makefile.bak", "GNUmakefile",
		"Dockerfile", "Dockerfile.dev", "CMakeLists.txt", "notes.txt", "a.tar.gz",
		"config.yaml", "x.yml", "README.md", "a.c", "b.h", "index.tsx", ".bashrc",
		".zshrc", "go.mod", "go.sum", "Cargo.toml", "package.json", "a.json.bak",
		"weird.unknownext", "noext", "x.go~", "configure.ac", "meson.build", "a.rs",
	}
	// Twice: the second pass is served from the memo.
	for pass := 0; pass < 2; pass++ {
		for _, n := range names {
			want, got := lexers.Match(n), matchLexer(n)
			if (want == nil) != (got == nil) || (want != nil && want.Config().Name != got.Config().Name) {
				t.Errorf("pass %d %q: matchLexer=%v, chroma=%v", pass, n, got, want)
			}
		}
	}
}
