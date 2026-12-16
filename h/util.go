package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// atomicWriteFile writes data to a temp file next to path and renames it into
// place. Rename replaces a pre-existing symlink instead of following it, so a
// planted link (e.g. in a shared /tmp) can never redirect the write to another
// file, and readers never observe a half-written file.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// shellQuote quotes s as a single POSIX shell word.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// splitCommand splits an $EDITOR / $PAGER style value ("code -w", "less -R")
// into program and arguments.
func splitCommand(s, fallback string) (string, []string) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return fallback, nil
	}
	return fields[0], fields[1:]
}

// sanitizeDisplay replaces C0/C1 control characters with a visible
// placeholder. File names, file contents, history lines and tool output are
// untrusted: printed raw, an embedded ESC sequence could repaint the screen,
// retitle the terminal or break the layout, and \r / \t move the cursor.
func sanitizeDisplay(s string) string {
	clean := true
	for _, r := range s {
		if isControlRune(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case isControlRune(r):
			b.WriteRune('�')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isControlRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)
}

// fitWidth truncates s (which may contain ANSI styling) to exactly width
// display cells, padding with spaces when it is shorter.
func fitWidth(s string, width int, tail string) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, tail)
		w = ansi.StringWidth(s)
	}
	if w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// expandPath resolves "~" and relative paths against base.
func expandPath(p, base string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p)
}

// displayPath abbreviates the home directory as "~" (only on a whole path
// component, so /home/al is not shown as "~" for /home/alice).
func displayPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
