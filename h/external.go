package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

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

type findResultMsg struct {
	results []string
	err     error
}

type grepResultMsg struct {
	results []GrepMatch
	err     error
}

const maxSearchResults = 300

// pruneDirs are skipped by both the find and grep integrations — they're
// noisy and rarely what someone is searching for.
var pruneDirs = []string{".git", "node_modules", ".venv", "__pycache__"}

func runFindCmd(dir, query string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(query) == "" {
			return findResultMsg{err: errString("검색어를 입력하세요")}
		}
		if _, err := exec.LookPath("find"); err != nil {
			return findResultMsg{err: errString("find 명령을 찾을 수 없습니다")}
		}

		args := []string{dir, "("}
		for i, p := range pruneDirs {
			if i > 0 {
				args = append(args, "-o")
			}
			args = append(args, "-name", p)
		}
		args = append(args, ")", "-prune", "-o", "-iname", "*"+query+"*", "-print")

		out, _ := exec.Command("find", args...).Output()
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		var results []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			results = append(results, l)
			if len(results) >= maxSearchResults {
				break
			}
		}
		sort.Strings(results)
		return findResultMsg{results: results}
	}
}

func runGrepCmd(dir, query string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(query) == "" {
			return grepResultMsg{err: errString("검색어를 입력하세요")}
		}
		if _, err := exec.LookPath("grep"); err != nil {
			return grepResultMsg{err: errString("grep 명령을 찾을 수 없습니다")}
		}

		args := []string{"-rIn"}
		for _, p := range pruneDirs {
			args = append(args, "--exclude-dir="+p)
		}
		args = append(args, "-e", query, dir)

		out, _ := exec.Command("grep", args...).Output()
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		var results []GrepMatch
		for _, l := range lines {
			if l == "" {
				continue
			}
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
			if len(results) >= maxSearchResults {
				break
			}
		}
		return grepResultMsg{results: results}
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
	entries []DUEntry
	err     error
}

// runDiskUsageCmd shells out to `du -a -d 1 -k <dir>` (the -d flag is
// understood by both GNU coreutils and BSD/macOS du), giving an
// on-demand depth-1 breakdown instead of recursively sizing every
// directory on every listing.
func runDiskUsageCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		if _, err := exec.LookPath("du"); err != nil {
			return duResultMsg{err: errString("du 명령을 찾을 수 없습니다")}
		}

		out, err := exec.Command("du", "-a", "-d", "1", "-k", dir).Output()
		if err != nil && len(out) == 0 {
			return duResultMsg{err: err}
		}

		absDir, _ := filepath.Abs(dir)
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		var entries []DUEntry
		for _, line := range lines {
			fields := strings.SplitN(strings.TrimSpace(line), "\t", 2)
			if len(fields) != 2 {
				fields = strings.SplitN(strings.TrimSpace(line), " ", 2)
				if len(fields) != 2 {
					continue
				}
			}
			kb, convErr := strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
			if convErr != nil {
				continue
			}
			p := strings.TrimSpace(fields[1])
			absP, _ := filepath.Abs(p)
			if absP == absDir {
				continue // skip the grand-total line for the queried dir itself
			}
			st, statErr := os.Stat(p)
			entries = append(entries, DUEntry{
				Name:  filepath.Base(p),
				Path:  p,
				Size:  kb * 1024,
				IsDir: statErr == nil && st.IsDir(),
			})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Size > entries[j].Size })
		return duResultMsg{entries: entries}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
