package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseGitStatusZMapsChildrenOfSubdirectory(t *testing.T) {
	// Output of `git status -z` run inside repo/sub: paths are repo-root
	// relative and must be mapped onto sub's immediate children only.
	out := []byte(" M sub/a.go\x00?? sub/newdir/\x00 M sub/deep/x.go\x00A  sub/deep/y.go\x00 M other/a.go\x00R  sub/new.txt\x00sub/old.txt\x00")
	got := map[string]string{}
	parseGitStatusZ(out, "sub/", got)
	want := map[string]string{"a.go": "M", "newdir": "?", "deep": "M", "new.txt": "R"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q want %q (all: %v)", k, got[k], v, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected entries: %v", got)
	}
	if _, leaked := got["old.txt"]; leaked {
		t.Error("rename source must not be treated as its own entry")
	}
}

func TestBuildAICommandQuotesUntrustedValues(t *testing.T) {
	files := []string{"evil;touch PWNED", "it's.txt"}
	prompt := "$(touch PWNED) `touch PWNED`"
	for _, tmpl := range []string{"printf '%s\\n'", "printf '%s\\n' {prompt} {file} {dir}"} {
		cmdStr := buildAICommand(tmpl, prompt, files, "/tmp/a b")
		dir := t.TempDir()
		c := exec.Command("/bin/sh", "-c", cmdStr)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v\n%s", cmdStr, err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "PWNED")); err == nil {
			t.Fatalf("command injection through %q", cmdStr)
		}
		if !strings.Contains(string(out), "$(touch PWNED)") {
			t.Fatalf("prompt not passed literally: %s", out)
		}
	}
}

func TestSanitizeDisplayNeutralisesControlCharacters(t *testing.T) {
	got := sanitizeDisplay("a\x1b]0;title\x07b\rc\td")
	if strings.ContainsAny(got, "\x1b\x07\r\t") {
		t.Fatalf("control characters survived: %q", got)
	}
	if sanitizeDisplay("plain 한글.txt") != "plain 한글.txt" {
		t.Fatal("clean strings must be returned unchanged")
	}
}

func TestSortEntriesDescendingIsDeterministic(t *testing.T) {
	entries := []FileEntry{
		{Name: "b", lowerName: "b", Size: 1},
		{Name: "a", lowerName: "a", Size: 1},
		{Name: "dir", lowerName: "dir", IsDir: true},
		{Name: "c", lowerName: "c", Size: 5},
	}
	sortEntries(entries, "size", false)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ","); got != "dir,c,b,a" {
		t.Fatalf("got %s", got)
	}
}

func TestCopyPathNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	// Copying into the file's own directory duplicates it.
	if err := CopyPath(src, dir); err != nil {
		t.Fatal(err)
	}
	if err := CopyPath(src, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"f copy.txt", "f copy 2.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	if err := CopyPath(dir, filepath.Join(dir, "inner")); err == nil {
		t.Error("copying a directory into itself must fail")
	}
}

func TestArchiveBaseName(t *testing.T) {
	cases := map[string]string{"x.tar.gz": "x", "x.TAR.BZ2": "x", "y.tgz": "y", "z.zip": "z", "log.gz": "log"}
	for in, want := range cases {
		if got := archiveBaseName(in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
	if canExtract("pkg.deb") {
		t.Error(".deb must not open the extract dialog")
	}
}

func TestAtomicWriteReplacesSymlinkInsteadOfFollowing(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteFile(link, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Fatalf("write followed the symlink: victim now %q", data)
	}
}

func TestKeyBytesForwardsControlAndAltKeys(t *testing.T) {
	cases := []struct {
		msg  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyCtrlB}, "\x02"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b"), Alt: true}, "\x1bb"},
		{tea.KeyMsg{Type: tea.KeyEnter}, "\r"},
		{tea.KeyMsg{Type: tea.KeyUp}, "\x1b[A"},
	}
	for _, c := range cases {
		if got := string(keyBytes(c.msg)); got != c.want {
			t.Errorf("%v: got %q want %q", c.msg, got, c.want)
		}
	}
}

func TestStaleSearchResultIsDropped(t *testing.T) {
	m := InitialModel(".", "")
	m.ActiveModal = ModalFind
	m.searchSeq = 2
	next, _ := m.Update(findResultMsg{seq: 1, results: []string{"old"}})
	if len(next.(Model).FindResults) != 0 {
		t.Fatal("a result from an earlier search must be ignored")
	}
}

func TestChdirRefusesMissingDirectory(t *testing.T) {
	m := InitialModel(".", "")
	before := m.CurrentDir
	if m.chdir(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("chdir into a missing directory must fail")
	}
	if m.CurrentDir != before {
		t.Fatal("failed chdir must keep the current directory")
	}
}
