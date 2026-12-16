package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// runAction runs a mutating tmux command in the background and reports its
// status line through actionDoneMsg (which also reloads the list).
func (m Model) runAction(fn func() string) (tea.Model, tea.Cmd) {
	return m, func() tea.Msg { return actionDoneMsg{message: fn()} }
}

// sessionReadyMsg reports that a tmux session — created first if it didn't
// already exist — is ready to attach to.
type sessionReadyMsg struct {
	sessName string
	dir      string // workspace directory the session was opened for, if any
	err      string
	warn     bool // true = "⚠️" (session no longer exists, not created), false = "❌" (tmux failure)
}

// ensureSessionCmd moves tmux's has-session/new-session shell-outs off the
// Update() path. If create is false, a missing session is reported as a
// warning instead of being created (used for "최근" entries that name an
// exact session, where conjuring a same-named session back would be wrong).
func ensureSessionCmd(sessName, dir string, create bool) tea.Cmd {
	return func() tea.Msg {
		if !HasSession(sessName) {
			if !create {
				return sessionReadyMsg{sessName: sessName, err: "세션이 더 이상 존재하지 않습니다.", warn: true}
			}
			args := []string{"new-session", "-d", "-s", sessName}
			if dir != "" {
				if st, err := os.Stat(dir); err == nil && st.IsDir() {
					args = append(args, "-c", dir)
				} else {
					dir = ""
				}
			}
			_, stderr, ok := tmuxRun(args...)
			if !ok {
				return sessionReadyMsg{sessName: sessName, err: tmuxErrMsg("", stderr)}
			}
		}
		return sessionReadyMsg{sessName: sessName, dir: dir}
	}
}

// selectPaneCmd focuses pane (optionally entering copy mode first) off the
// event loop, then connects to its window through sessionReadyMsg.
func selectPaneCmd(pane, window string, copyMode bool) tea.Cmd {
	return func() tea.Msg {
		if copyMode {
			if _, stderr, ok := tmuxRun("copy-mode", "-t", pane); !ok {
				return sessionReadyMsg{err: tmuxErrMsg("", stderr)}
			}
		}
		tmuxRun("select-pane", "-t", pane)
		return sessionReadyMsg{sessName: window}
	}
}

// connectAndQuit records the connection in the recent list and exits; main
// then attaches/switches the real terminal to target. dir is the workspace
// directory when the session was opened from one.
func (m Model) connectAndQuit(target, dir string) (tea.Model, tea.Cmd) {
	if dir != "" {
		m.Recent = RecordRecent(m.Recent, "workspaces", dir, target)
	} else {
		// "sess:1" / "sess:1.%3" → remember the session itself, which is
		// what a recent entry can reconnect to later.
		session := target
		if idx := strings.IndexByte(session, ':'); idx != -1 {
			session = session[:idx]
		}
		if session != "" && !strings.HasPrefix(session, "%") {
			m.Recent = RecordRecent(m.Recent, "sessions", session, session)
		}
	}
	SaveRecent(m.Recent)
	m.PendingOp = "connect"
	m.PendingTarget = target
	return m, tea.Quit
}

func (m Model) detachAndQuit() (tea.Model, tea.Cmd) {
	m.PendingOp = "detach"
	return m, tea.Quit
}

func (m Model) tryDetach() (tea.Model, tea.Cmd) {
	if os.Getenv("TMUX") != "" {
		return m.detachAndQuit()
	}
	m.Message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
	return m, nil
}

func (m *Model) openPrompt(title, label, placeholder, purpose, target string) {
	m.ActiveModal = ModalPrompt
	m.PromptTitle = title
	m.PromptLabel = label
	m.PromptPurpose = purpose
	m.PromptTarget = target
	m.ModalInput.Reset()
	m.ModalInput.Placeholder = placeholder
	m.ModalInput.Focus()
}

func (m *Model) openConfirm(text, purpose, target string) {
	m.ActiveModal = ModalConfirm
	m.ConfirmText = text
	m.ConfirmPurpose = purpose
	m.ConfirmTarget = target
}

// addBookmark appends a bookmark unless the same path is already saved.
func (m *Model) addBookmark(name, path string) {
	for _, b := range m.Bookmarks {
		if b.Path == path && b.Name == name {
			m.Message = "⭐  이미 북마크에 있습니다."
			return
		}
	}
	m.Bookmarks = append(append([]Bookmark{}, m.Bookmarks...), Bookmark{Name: name, Path: path})
	SaveBookmarks(m.Bookmarks)
	m.Message = "✅  북마크에 추가했습니다."
}

// exactSession turns a session name into an exact-match target: a bare name
// is also matched as a prefix / pattern by tmux, so "web" could hit "webapp".
func exactSession(name string) string { return "=" + name }

func (m Model) handlePromptSubmit(value string) (tea.Model, tea.Cmd) {
	purpose, target := m.PromptPurpose, m.PromptTarget
	session := m.Session

	switch purpose {
	case "search":
		if value == "" {
			return m, nil
		}
		needle := strings.ToLower(value)
		n := len(m.Items)
		start := m.SelectedIdx[m.Screen]
		// Search forward from the item after the cursor so repeating the
		// same query steps through every match.
		for off := 1; off <= n; off++ {
			i := (start + off) % n
			if strings.Contains(strings.ToLower(strings.Join(detailFor(m.Items[i]), " ")), needle) {
				m.SelectedIdx[m.Screen] = i
				m.refreshPreview()
				return m, nil
			}
		}
		m.Message = fmt.Sprintf("⚠️  '%s'을 찾지 못했습니다.", value)
		return m, nil

	case "new_session":
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m, func() tea.Msg {
			if HasSession(value) {
				return sessionReadyMsg{err: fmt.Sprintf("'%s' 세션이 이미 있습니다.", value), warn: true}
			}
			return ensureSessionCmd(value, "", true)()
		}

	case "rename_session":
		if value == "" || value == target {
			return m, nil
		}
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m.runAction(func() string {
			if errMsg := SessionNameError(value, target); errMsg != "" {
				return "⚠️  " + errMsg
			}
			return tmuxAction(fmt.Sprintf("'%s'으로 변경했습니다.", value), "rename-session", "-t", exactSession(target), value)
		})

	case "clone_group":
		if errMsg := sessionNameSyntaxError(value); errMsg != "" {
			m.Message = "⚠️  " + errMsg
			return m, nil
		}
		return m.runAction(func() string {
			if errMsg := SessionNameError(value, ""); errMsg != "" {
				return "⚠️  " + errMsg
			}
			return tmuxAction("그룹 세션을 만들었습니다.", "new-session", "-d", "-t", exactSession(target), "-s", value)
		})

	case "rename_window":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("창 이름을 변경했습니다.", "rename-window", "-t", target, value)
			})
		}

	case "move_window", "swap_window":
		if value != "" {
			cmdName := "move-window"
			if purpose == "swap_window" {
				cmdName = "swap-window"
			}
			return m.runAction(func() string {
				return tmuxAction("창 위치를 변경했습니다.", cmdName, "-s", target, "-t", session+":"+value)
			})
		}

	case "link_window":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("창을 연결했습니다.", "link-window", "-s", target, "-t", value+":")
			})
		}

	case "separate_window":
		if value != "" {
			return m.runAction(func() string { return SeparateWindow(target, value) })
		}

	case "rename_pane":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("제목을 변경했습니다.", "select-pane", "-t", target, "-T", value)
			})
		}

	case "join_pane":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("패널을 합쳤습니다.", "join-pane", "-d", "-s", target, "-t", value)
			})
		}

	case "switch_client":
		if value != "" {
			return m.runAction(func() string {
				return tmuxAction("클라이언트를 이동했습니다.", "switch-client", "-c", target, "-t", value)
			})
		}

	case "kill_server":
		if value == "KILL" {
			m.Message = "⏳  서버를 종료하는 중..."
			return m, func() tea.Msg {
				tmuxRun("kill-server")
				return tea.Quit()
			}
		}
		if value != "" {
			m.Message = "서버 종료를 취소했습니다."
		}
	}

	return m, nil
}

func (m Model) handleConfirmSubmit(purpose, target string) (tea.Model, tea.Cmd) {
	var args []string
	var success string
	switch purpose {
	case "kill_session":
		success, args = "세션을 종료했습니다.", []string{"kill-session", "-t", exactSession(target)}
	case "kill_session_others":
		success, args = "세션을 종료했습니다.", []string{"kill-session", "-a", "-t", exactSession(target)}
	case "kill_window":
		success, args = "창을 종료했습니다.", []string{"kill-window", "-t", target}
	case "unlink_window":
		success, args = "연결을 해제했습니다.", []string{"unlink-window", "-t", target}
	case "kill_pane":
		success, args = "패널을 종료했습니다.", []string{"kill-pane", "-t", target}
	case "detach_client":
		success, args = "클라이언트를 분리했습니다.", []string{"detach-client", "-t", target}
	case "detach_client_others":
		success, args = "다른 클라이언트를 모두 분리했습니다.", []string{"detach-client", "-a", "-t", target}
	case "delete_bookmark":
		idx, _ := strconv.Atoi(target)
		if idx >= 0 && idx < len(m.Bookmarks) {
			m.Bookmarks = append(append([]Bookmark{}, m.Bookmarks[:idx]...), m.Bookmarks[idx+1:]...)
			SaveBookmarks(m.Bookmarks)
			m.Message = "✅  북마크를 삭제했습니다."
		}
		m.reloadItems()
		return m, nil
	default:
		return m, nil
	}
	return m.runAction(func() string { return tmuxAction(success, args...) })
}

// serverInfoMsg carries `tmux info` output for the server-info modal.
type serverInfoMsg struct{ lines []string }

func (m Model) handleCommandMenuSubmit(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "detach":
		return m.tryDetach()
	case "1":
		home, _ := os.UserHomeDir()
		conf := filepath.Join(home, ".tmux.conf")
		return m.runAction(func() string {
			return tmuxAction("설정을 다시 읽었습니다.", "source-file", conf)
		})
	case "2":
		return m.runAction(func() string { return ToggleOption("mouse") })
	case "3":
		return m.runAction(func() string { return ToggleOption("status") })
	case "4":
		return m.runAction(func() string { return ToggleOption("renumber-windows") })
	case "5":
		m.Message = "⏳  서버 정보를 불러오는 중..."
		return m, func() tea.Msg {
			info, err := ServerInfo()
			if err != nil {
				return serverInfoMsg{lines: []string{err.Error()}}
			}
			return serverInfoMsg{lines: strings.Split(strings.TrimRight(info, "\n"), "\n")}
		}
	case "6":
		m.openPrompt("☠️  전체 서버 종료", "확인", "KILL 입력", "kill_server", "")
		return m, nil
	}
	return m, nil
}
