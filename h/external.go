package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ────────────────────────────────────────────────────────────────
// 쉘 명령어 히스토리 (~/.bash_history, ~/.zsh_history)
// ────────────────────────────────────────────────────────────────

// LoadShellHistory reads the current shell's history file and returns
// up to `limit` most-recent, de-duplicated commands (newest first).
func LoadShellHistory(limit int) []string {
	path := os.Getenv("HISTFILE")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		shell := os.Getenv("SHELL")
		candidates := []string{}
		switch {
		case strings.Contains(shell, "zsh"):
			candidates = []string{filepath.Join(home, ".zsh_history"), filepath.Join(home, ".bash_history")}
		case strings.Contains(shell, "bash"):
			candidates = []string{filepath.Join(home, ".bash_history"), filepath.Join(home, ".zsh_history")}
		default:
			candidates = []string{filepath.Join(home, ".zsh_history"), filepath.Join(home, ".bash_history")}
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				path = c
				break
			}
		}
	}
	if path == "" {
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	lines := strings.Split(string(data), "\n")
	seen := make(map[string]bool)
	var cmds []string
	for i := len(lines) - 1; i >= 0 && len(cmds) < limit; i-- {
		line := lines[i]
		// zsh extended history: ": <epoch>:<duration>;<command>"
		if strings.HasPrefix(line, ": ") {
			if idx := strings.Index(line, ";"); idx != -1 {
				line = line[idx+1:]
			}
		}
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		cmds = append(cmds, line)
	}
	return cmds
}

// ────────────────────────────────────────────────────────────────
// 파일명 재귀 검색 (find 대체) / 파일 내용 재귀 검색 (grep 대체)
// ────────────────────────────────────────────────────────────────

type GrepMatch struct {
	Path string
	Line int
	Text string
}

// seq ties each result to the request that produced it, so a slow search
// finishing after the user started another one (or closed the modal) is
// discarded instead of overwriting the newer state.
type findResultMsg struct {
	seq     int
	results []string
	err     error
}

type grepResultMsg struct {
	seq     int
	results []GrepMatch
	err     error
}

const (
	maxSearchResults = 300
	searchTimeout    = 30 * time.Second
	duTimeout        = 2 * time.Minute
)

// pruneDirs are skipped by both the find and grep integrations — they're
// noisy and rarely what someone is searching for.
var pruneDirs = []string{".git", "node_modules", ".venv", "__pycache__"}

// runLines runs a command and returns at most maxLines non-empty stdout lines.
// It stops reading — and kills the process — as soon as enough lines have
// arrived, so a search over a huge tree neither buffers megabytes of output
// nor keeps running in the background after the result cap is reached.
func runLines(timeout time.Duration, maxLines int, name string, args ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var lines []string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		if l := scanner.Text(); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
			if len(lines) >= maxLines {
				break
			}
		}
	}
	cancel() // stop the process if we quit reading early
	_ = cmd.Wait()
	if ctx.Err() == context.DeadlineExceeded && len(lines) == 0 {
		return nil, errString("검색 시간이 초과되었습니다")
	}
	return lines, nil
}

func runFindCmd(seq int, dir, query string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(query) == "" {
			return findResultMsg{seq: seq, err: errString("검색어를 입력하세요")}
		}
		if _, err := exec.LookPath("find"); err != nil {
			return findResultMsg{seq: seq, err: errString("find 명령을 찾을 수 없습니다")}
		}

		// "./" guarantees find never parses a directory named like an
		// option ("-delete") as an expression.
		root := dir
		if !filepath.IsAbs(root) {
			root = "./" + root
		}
		args := []string{root, "("}
		for i, p := range pruneDirs {
			if i > 0 {
				args = append(args, "-o")
			}
			args = append(args, "-name", p)
		}
		pattern := query
		if !strings.ContainsAny(query, "*?[") {
			pattern = "*" + query + "*"
		}
		args = append(args, ")", "-prune", "-o", "-iname", pattern, "-print")

		results, err := runLines(searchTimeout, maxSearchResults, "find", args...)
		if err != nil {
			return findResultMsg{seq: seq, err: err}
		}
		sort.Strings(results)
		return findResultMsg{seq: seq, results: results}
	}
}

func runGrepCmd(seq int, dir, query string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(query) == "" {
			return grepResultMsg{seq: seq, err: errString("검색어를 입력하세요")}
		}
		if _, err := exec.LookPath("grep"); err != nil {
			return grepResultMsg{seq: seq, err: errString("grep 명령을 찾을 수 없습니다")}
		}

		// -s: hide unreadable-file noise; "--" before dir so a path can
		// never be parsed as an option.
		args := []string{"-rIns"}
		for _, p := range pruneDirs {
			args = append(args, "--exclude-dir="+p)
		}
		args = append(args, "-e", query, "--", dir)

		lines, err := runLines(searchTimeout, maxSearchResults, "grep", args...)
		if err != nil {
			return grepResultMsg{seq: seq, err: err}
		}
		results := make([]GrepMatch, 0, len(lines))
		for _, l := range lines {
			parts := strings.SplitN(l, ":", 3)
			if len(parts) < 3 {
				continue
			}
			lineNo, convErr := strconv.Atoi(parts[1])
			if convErr != nil {
				continue
			}
			results = append(results, GrepMatch{
				Path: parts[0],
				Line: lineNo,
				Text: strings.TrimSpace(parts[2]),
			})
		}
		return grepResultMsg{seq: seq, results: results}
	}
}

// ────────────────────────────────────────────────────────────────
// 용량 보기 (du -d 1 대체)
// ────────────────────────────────────────────────────────────────

type DUEntry struct {
	Name  string
	Path  string
	Size  int64
	IsDir bool
}

type duResultMsg struct {
	seq     int
	entries []DUEntry
	err     error
}

// runDiskUsageCmd shells out to `du -a -d 1 -k <dir>` (the -d flag is
// understood by both GNU coreutils and BSD/macOS du), giving an
// on-demand depth-1 breakdown instead of recursively sizing every
// directory on every listing.
func runDiskUsageCmd(seq int, dir string) tea.Cmd {
	return func() tea.Msg {
		if _, err := exec.LookPath("du"); err != nil {
			return duResultMsg{seq: seq, err: errString("du 명령을 찾을 수 없습니다")}
		}

		ctx, cancel := context.WithTimeout(context.Background(), duTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, "du", "-a", "-d", "1", "-k", "--", dir).Output()
		if err != nil && len(out) == 0 {
			if ctx.Err() == context.DeadlineExceeded {
				return duResultMsg{seq: seq, err: errString("용량 계산 시간이 초과되었습니다")}
			}
			return duResultMsg{seq: seq, err: err}
		}

		absDir, _ := filepath.Abs(dir)
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		entries := make([]DUEntry, 0, len(lines))
		for _, line := range lines {
			fields := strings.SplitN(line, "\t", 2)
			if len(fields) != 2 {
				continue
			}
			kb, convErr := strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
			if convErr != nil {
				continue
			}
			p := fields[1] // not trimmed: names may legitimately end in spaces
			absP, _ := filepath.Abs(p)
			if absP == absDir {
				continue // skip the grand-total line for the queried dir itself
			}
			st, statErr := os.Lstat(p)
			entries = append(entries, DUEntry{
				Name:  filepath.Base(p),
				Path:  p,
				Size:  kb * 1024,
				IsDir: statErr == nil && st.IsDir(),
			})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Size > entries[j].Size })
		return duResultMsg{seq: seq, entries: entries}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
