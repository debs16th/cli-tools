package main

import (
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type previewRequest struct {
	seq                int
	key                string
	entry              FileEntry
	maxLines, maxWidth int
}

type previewMsg struct {
	seq     int
	key     string
	content string
}

// latestPreviewSeq lets a preview job that was superseded before it got to
// run (the cursor kept moving) skip its work instead of highlighting a file
// nobody will see.
var latestPreviewSeq atomic.Int64

func previewCmd(r previewRequest) tea.Cmd {
	latestPreviewSeq.Store(int64(r.seq))
	return func() tea.Msg {
		if latestPreviewSeq.Load() != int64(r.seq) {
			return nil
		}
		var content string
		if !r.entry.IsDir && canListArchive(r.entry.Name) {
			content = previewArchive(r.entry.Path, r.maxLines, r.maxWidth)
		} else {
			content = GeneratePreview(&r.entry, r.maxLines, r.maxWidth)
		}
		return previewMsg{seq: r.seq, key: r.key, content: content}
	}
}

type gitStatusMsg struct {
	seq    int
	dir    string
	status map[string]string
}

// execDoneMsg reports that an external program run via tea.ExecProcess
// (editor, pager, AI tool, history command) has exited.
type execDoneMsg struct {
	what string
	err  error
}

// fileOpDoneMsg reports the outcome of a background copy/delete/extract.
type fileOpDoneMsg struct{ status string }

func gitStatusCmd(seq int, dir string) tea.Cmd {
	return func() tea.Msg {
		return gitStatusMsg{seq: seq, dir: dir, status: GetGitStatusMap(dir)}
	}
}

// execCmd hands the terminal to c and reports back when it exits, so the
// listing is refreshed (the program may have changed files) and launch
// failures (e.g. a misspelt $EDITOR) are shown instead of silently ignored.
func execCmd(c *exec.Cmd, what string) tea.Cmd {
	return tea.ExecProcess(c, func(err error) tea.Msg { return execDoneMsg{what: what, err: err} })
}

// runFileOp runs a slow filesystem operation in the background; large copies
// or deletes would otherwise freeze the whole UI until they finished.
func (m *Model) runFileOp(progress string, fn func() string) tea.Cmd {
	m.busyOps++
	m.setStatus(progress, time.Hour)
	return func() tea.Msg { return fileOpDoneMsg{status: fn()} }
}

// pendingCmds turns work requested during Update (git refresh, preview) into
// commands. Requests are coalesced: several reloads in one Update cost one
// `git status`.
func (m *Model) pendingCmds() []tea.Cmd {
	var cmds []tea.Cmd
	if m.gitWant {
		m.gitWant = false
		cmds = append(cmds, gitStatusCmd(m.gitSeq, m.CurrentDir))
	}
	if m.previewWant != nil {
		cmds = append(cmds, previewCmd(*m.previewWant))
		m.previewWant = nil
	}
	return cmds
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(append(m.pendingCmds(), textinput.Blink)...)
}
