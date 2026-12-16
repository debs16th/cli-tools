package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// buildAICommand renders an AI tool's command line. Every value inserted into
// the shell string — prompt, file names, directory — is shell-quoted: they are
// user/filesystem controlled, and a file named `x;rm -rf ~` or a prompt
// containing `$(…)` must reach the tool as text, never run as shell code.
func buildAICommand(template, prompt string, files []string, dir string) string {
	quotedFiles := make([]string, len(files))
	for i, f := range files {
		quotedFiles[i] = shellQuote(f)
	}
	if strings.Contains(template, "{prompt}") || strings.Contains(template, "{file}") || strings.Contains(template, "{dir}") {
		return strings.NewReplacer(
			"{prompt}", shellQuote(prompt),
			"{file}", strings.Join(quotedFiles, " "),
			"{dir}", shellQuote(dir),
		).Replace(template)
	}
	if prompt == "" {
		return template
	}
	if len(files) > 0 {
		prompt = fmt.Sprintf("[%s] %s", strings.Join(files, " "), prompt)
	}
	return template + " " + shellQuote(prompt)
}

func userShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

func (m *Model) handleModalSubmit() tea.Cmd {
	modal := m.ActiveModal
	m.ActiveModal = ModalNone

	switch modal {
	case ModalMkdir:
		name := strings.TrimSpace(m.ModalInput.Value())
		if name != "" {
			path := expandPath(name, m.CurrentDir)
			if err := os.MkdirAll(path, 0755); err != nil {
				m.setStatus(fmt.Sprintf("❌ 폴더 생성 실패: %v", err), 3*time.Second)
			} else {
				m.setStatus(fmt.Sprintf("✅ 폴더 생성: %s", sanitizeDisplay(name)), 2*time.Second)
			}
			m.ReloadDirectory()
			if filepath.Dir(path) == m.CurrentDir {
				m.selectName(filepath.Base(path))
			}
		}

	case ModalRename:
		newName := strings.TrimSpace(m.ModalInput.Value())
		entry := m.cursorEntry()
		if newName == "" || entry == nil || entry.Name == ".." || newName == entry.Name {
			break
		}
		oldPath := entry.Path
		newPath := expandPath(newName, m.CurrentDir)
		if strings.HasSuffix(newName, "/") {
			// "dir/" target: move into that directory, keeping the name.
			if st, err := os.Stat(newPath); err == nil && st.IsDir() {
				newPath = filepath.Join(newPath, entry.Name)
			}
		}
		// os.Rename silently replaces an existing file; refuse instead
		// (a case-only rename of the same file is still allowed).
		if st, err := os.Lstat(newPath); err == nil {
			if oldSt, oerr := os.Lstat(oldPath); oerr != nil || !os.SameFile(st, oldSt) {
				m.setStatus(fmt.Sprintf("❌ 이미 존재합니다: %s", sanitizeDisplay(displayPath(newPath))), 3*time.Second)
				break
			}
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			m.setStatus(fmt.Sprintf("❌ 이름 변경 실패: %v", err), 3*time.Second)
			break
		}
		if oldSize, marked := m.Marked[oldPath]; marked {
			delete(m.Marked, oldPath)
			m.Marked[newPath] = oldSize
		}
		m.setStatus(fmt.Sprintf("✅ 이름 변경: %s", sanitizeDisplay(newName)), 2*time.Second)
		m.ReloadDirectory()
		if filepath.Dir(newPath) == m.CurrentDir {
			m.selectName(filepath.Base(newPath))
		}

	case ModalBookmarks:
		if m.SelectedBookmarkIdx < len(m.Bookmarks) {
			m.chdir(expandPath(m.Bookmarks[m.SelectedBookmarkIdx].Path, m.CurrentDir))
		}

	case ModalTheme:
		m.setStatus(fmt.Sprintf("🎨 테마 적용: %s", m.Theme.Name), 2*time.Second)

	case ModalArchiveExtract:
		entry := m.cursorEntry()
		if entry == nil || entry.IsDir || !canExtract(entry.Name) {
			break
		}
		archivePath := entry.Path
		destDirName := strings.TrimSpace(m.ModalInput.Value())
		if destDirName == "" {
			destDirName = "."
		}
		targetDest := expandPath(destDirName, m.CurrentDir)
		shown := sanitizeDisplay(destDirName)
		return m.runFileOp("⏳ 압축 해제 중...", func() string {
			if err := ExtractArchive(archivePath, targetDest); err != nil {
				return fmt.Sprintf("❌ 압축 해제 실패: %v", err)
			}
			return fmt.Sprintf("✅ 압축 해제 완료: %s", shown)
		})

	case ModalDelete:
		targets := m.targets()
		if len(targets) == 0 {
			break
		}
		m.clearMarks()
		if m.DeleteSafeMode {
			return m.runFileOp(fmt.Sprintf("⏳ %d개 항목을 휴지통으로 이동 중...", len(targets)), func() string {
				count, err := MoveToTrash(targets)
				if err != nil {
					return fmt.Sprintf("❌ 휴지통 이동 실패 (%d개 완료): %v", count, err)
				}
				return fmt.Sprintf("🗑️ %d개 항목을 휴지통으로 안전하게 이동했습니다.", count)
			})
		}
		return m.runFileOp(fmt.Sprintf("⏳ %d개 항목 영구 삭제 중...", len(targets)), func() string {
			count := 0
			var firstErr error
			for _, t := range targets {
				if err := os.RemoveAll(t); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				count++
			}
			if firstErr != nil {
				return fmt.Sprintf("⚠️ %d개 삭제, %d개 실패: %v", count, len(targets)-count, firstErr)
			}
			return fmt.Sprintf("⚠️ %d개 항목 영구 삭제 완료", count)
		})

	case ModalAI:
		if m.SelectedAIIdx >= len(m.AITools) {
			break
		}
		tool := m.AITools[m.SelectedAIIdx]
		prompt := strings.TrimSpace(m.ModalInput.Value())

		var files []string
		for _, p := range m.targets() {
			rel, err := filepath.Rel(m.CurrentDir, p)
			if err != nil {
				rel = p
			}
			files = append(files, rel)
		}

		c := exec.Command(userShell(), "-c", buildAICommand(tool.Command, prompt, files, m.CurrentDir))
		c.Dir = m.CurrentDir
		return execCmd(c, tool.Name)

	case ModalCopy:
		dest := strings.TrimSpace(m.ModalInput.Value())
		targets := m.targets()
		if dest == "" || len(targets) == 0 {
			break
		}
		destDir := expandPath(dest, m.CurrentDir)
		m.clearMarks()
		return m.runFileOp(fmt.Sprintf("⏳ %d개 항목 복사 중...", len(targets)), func() string {
			okCount := 0
			var firstErr error
			for _, src := range targets {
				if err := CopyPath(src, destDir); err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("%s: %w", filepath.Base(src), err)
					}
					continue
				}
				okCount++
			}
			if firstErr != nil {
				return fmt.Sprintf("⚠️ 복사 완료 %d개, 실패 %d개 (%v)", okCount, len(targets)-okCount, firstErr)
			}
			return fmt.Sprintf("✅ %d개 항목 복사 완료 → %s", okCount, displayPath(destDir))
		})

	case ModalHistory:
		filtered := m.filteredHistory()
		if m.SelectedHistoryIdx < len(filtered) {
			cmdStr := filtered[m.SelectedHistoryIdx]
			// tea.ExecProcess hands the terminal to the child and h
			// redraws the instant it exits — a fast command (ls, git
			// status, ...) would flash its output and vanish before
			// it could be read. Pause on a plain `read` (portable
			// across bash/zsh/sh, unlike bash-only `read -p`) so the
			// output stays on screen until the user acknowledges it.
			// The command runs in a subshell so an `exit` or `set -e`
			// inside it cannot skip the pause.
			wrapped := "(" + cmdStr + "\n); echo; echo '[Enter를 누르면 h로 돌아갑니다 / press Enter to return to h]'; read _h_ret"
			c := exec.Command(userShell(), "-c", wrapped)
			c.Dir = m.CurrentDir
			return execCmd(c, "명령")
		}

	case ModalDiskUsage:
		if m.SelectedDUIdx < len(m.DiskUsageEntries) {
			e := m.DiskUsageEntries[m.SelectedDUIdx]
			m.jumpToPath(e.Path)
		}

	case ModalFind:
		if m.SelectedSearchIdx < len(m.FindResults) {
			m.jumpToPath(m.FindResults[m.SelectedSearchIdx])
		}
		m.SearchResultsPhase = false

	case ModalGrep:
		if m.SelectedSearchIdx < len(m.GrepResults) {
			m.jumpToPath(m.GrepResults[m.SelectedSearchIdx].Path)
		}
		m.SearchResultsPhase = false
	}

	return nil
}

// SaveExitDir records the final directory for shell integration.
//
// The /tmp files are kept for older shell snippets that read them, but are
// written atomically (temp file + rename): a plain WriteFile follows a symlink
// another local user could plant at that predictable /tmp path, truncating
// whatever file it points to.
func (m *Model) SaveExitDir() {
	data := []byte(m.CurrentDir)
	tmpDir := os.TempDir()
	uid := os.Getenv("USER")
	if uid == "" {
		uid = "default"
	}
	_ = atomicWriteFile(filepath.Join(tmpDir, fmt.Sprintf(".h_last_dir_%s", uid)), data, 0600)
	_ = atomicWriteFile(filepath.Join(tmpDir, ".h_last_dir"), data, 0600)

	// Session-specific cwd-file (created by the shell wrapper via mktemp).
	if m.CwdFile != "" {
		_ = os.WriteFile(m.CwdFile, data, 0600)
	}
}
