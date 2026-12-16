package main

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// lexers.Match tests the file name against every glob of every lexer
// (hundreds of filepath.Match calls, ~4ms) — most of a preview's cost. The
// result is a pure function of the base name, so it is memoised.
//
// Sharing goes further than the exact name. A glob of the form "*.<P>",
// where <P> contains no '*', matches a name only through the name's
// suffix starting at one of its dots, so for "stem.rest" (stem without
// dots) it is decided by ".rest" alone. Every other glob ("Makefile",
// "Dockerfile.*", "*_test.go") is a "name glob" and is checked first; when
// none of those match, the lexer is cached under the ".rest" key and reused
// for every other file with that extension.
var lexerMemo = struct {
	sync.Mutex
	byKey     map[string]chroma.Lexer // nil value = no lexer matched
	nameGlobs []string
}{byKey: map[string]chroma.Lexer{}}

var initNameGlobs = sync.OnceFunc(func() {
	for _, l := range lexers.GlobalLexerRegistry.Lexers {
		cfg := l.Config()
		for _, globs := range [][]string{cfg.Filenames, cfg.AliasFilenames} {
			for _, g := range globs {
				if !isSuffixGlob(g) {
					lexerMemo.nameGlobs = append(lexerMemo.nameGlobs, g)
				}
			}
		}
	}
})

// backupSuffixes mirrors chroma's (unexported) ignoredSuffixes.
var backupSuffixes = []string{
	"~", ".bak", ".old", ".orig",
	".dpkg-dist", ".dpkg-old", ".ucf-dist", ".ucf-new", ".ucf-old",
	".rpmnew", ".rpmorig", ".rpmsave",
	".in",
}

// isSuffixGlob reports whether g is "*." followed by a pattern without '*'.
func isSuffixGlob(g string) bool {
	return strings.HasPrefix(g, "*.") && !strings.Contains(g[1:], "*")
}

// matchLexer is lexers.Match with memoisation.
func matchLexer(name string) chroma.Lexer {
	initNameGlobs()
	name = filepath.Base(name)
	key := "=" + name // exact-name key
	if dot := strings.IndexByte(name, '.'); dot > 0 && !matchesNameGlob(name) {
		key = name[dot:] // ".rest" key, shared by the whole extension
	}

	lexerMemo.Lock()
	l, ok := lexerMemo.byKey[key]
	lexerMemo.Unlock()
	if ok {
		return l
	}
	l = lexers.Match(name)
	lexerMemo.Lock()
	if len(lexerMemo.byKey) > 4096 {
		lexerMemo.byKey = map[string]chroma.Lexer{}
	}
	lexerMemo.byKey[key] = l
	lexerMemo.Unlock()
	return l
}

func matchesNameGlob(name string) bool {
	// chroma also tries every glob with a backup suffix appended
	// ("Makefile.bak"), so such names go through the exact-name path.
	for _, suf := range backupSuffixes {
		if strings.HasSuffix(name, suf) {
			return true
		}
	}
	for _, g := range lexerMemo.nameGlobs {
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}
