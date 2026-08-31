package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/dustin/go-humanize"
	"github.com/mattn/go-runewidth"
)

var BinaryExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".ico": true, ".tiff": true, ".svg": true,
	".zip": true, ".tar": true, ".gz": true, ".7z": true, ".rar": true, ".deb": true, ".rpm": true, ".iso": true, ".dmg": true,
	".pdf": true, ".exe": true, ".bin": true, ".so": true, ".dylib": true, ".dll": true, ".o": true, ".a": true, ".wasm": true,
	".mp3": true, ".wav": true, ".flac": true, ".m4a": true, ".ogg": true, ".aac": true,
	".mp4": true, ".mkv": true, ".mov": true, ".avi": true, ".webm": true,
}

const maxPreviewBytes = 256 * 1024

func isBinaryFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return false
	}
	return bytes.IndexByte(buf[:n], 0) != -1
}

func GeneratePreview(entry *FileEntry, maxLines int, maxWidth int) string {
	if entry == nil {
		return "선택된 파일이 없습니다."
	}

	if maxWidth < 15 {
		maxWidth = 15
	}

	if entry.IsDir {
		subEntries, err := os.ReadDir(entry.Path)
		if err != nil {
			return fmt.Sprintf("디렉터리 접근 오류: %v", err)
		}
		var dirCount, fileCount int
		for _, se := range subEntries {
			if se.IsDir() {
				dirCount++
			} else {
				fileCount++
			}
		}

		var lines []string
		badgeDir := fmt.Sprintf("📁 디렉터리: %d개", dirCount)
		badgeFile := fmt.Sprintf("📄 파일: %d개", fileCount)
		lines = append(lines, fmt.Sprintf("%s   %s", badgeDir, badgeFile))
		lines = append(lines, ""+strings.Repeat("─", maxWidth)+"")

		limit := maxLines - 3
		if limit > len(subEntries) {
			limit = len(subEntries)
		}
		for i := 0; i < limit; i++ {
			se := subEntries[i]
			icon := "📄 "
			colorCode := ""
			if se.IsDir() {
				icon = "📁 "
				colorCode = ""
			}
			itemName := runewidth.Truncate(se.Name(), maxWidth-4, "…")
			lines = append(lines, fmt.Sprintf("%s%s%s", colorCode, icon, itemName))
		}
		return strings.Join(lines, "\n")
	}

	ext := strings.ToLower(entry.Ext)

	// Archive preview
	if isArchiveExt(ext) {
		archiveLines := previewArchive(entry.Path, maxLines, maxWidth)
		if len(archiveLines) > 0 {
			return strings.Join(archiveLines, "\n")
		}
	}

	if isImageExt(ext) {
		var lines []string
		lines = append(lines, fmt.Sprintf("🖼️  이미지 파일 : %s", entry.Name))
		lines = append(lines, fmt.Sprintf("📏 파일 용량   : %s (%s)", humanize.Bytes(uint64(entry.Size)), humanize.Comma(entry.Size)+" B"))
		lines = append(lines, fmt.Sprintf("⏱️ 수정 시각   : %s (%s)", entry.ModTime.Format("2006-01-02 15:04:05"), RelativeTimeString(entry.ModTime)))
		lines = append(lines, ""+strings.Repeat("─", maxWidth)+"")
		lines = append(lines, "┌───────────────────────────────┐")
		lines = append(lines, "│      ▲                        │")
		lines = append(lines, "│     ▲▲▲       ●              │")
		lines = append(lines, "│    ▲▲▲▲▲    ●●●             │")
		lines = append(lines, "│   ▲▲▲▲▲▲▲  ▒▒▒▒▒▒▒           │")
		lines = append(lines, "│  █████████████████████████    │")
		lines = append(lines, "└───────────────────────────────┘")
		lines = append(lines, "  터미널 그래픽 미리보기 준비 완료")
		return strings.Join(lines, "\n")
	}

	if BinaryExtensions[ext] || isBinaryFile(entry.Path) {
		var lines []string
		extLabel := strings.ToUpper(strings.TrimPrefix(ext, ".")) + " 미디어 파일"
		if ext == "" || !BinaryExtensions[ext] {
			extLabel = "실행형 바이너리 파일"
		}
		lines = append(lines, fmt.Sprintf("🏷️  이름 : %s", entry.Name))
		lines = append(lines, fmt.Sprintf("📦 형식 : %s", extLabel))
		lines = append(lines, fmt.Sprintf("📏 용량 : %s (%s)", humanize.Bytes(uint64(entry.Size)), humanize.Comma(entry.Size)+" B"))
		lines = append(lines, fmt.Sprintf("⏱️ 수정 : %s (%s)", entry.ModTime.Format("2006-01-02 15:04:05"), RelativeTimeString(entry.ModTime)))
		lines = append(lines, fmt.Sprintf("🔒 권한 : %s (%04o)", entry.Mode.String(), entry.Mode.Perm()))
		lines = append(lines, ""+strings.Repeat("─", maxWidth)+"")
		lines = append(lines, "💡 바이너리/미디어 파일입니다.")
		lines = append(lines, "   F2: 상세 정보  │  p: 미리보기 토글")
		return strings.Join(lines, "\n")
	}

	// Read text / code file and apply Chroma syntax highlighting
	file, err := os.Open(entry.Path)
	if err != nil {
		return fmt.Sprintf("파일을 읽을 수 없습니다: %v", err)
	}
	defer file.Close()
	// A preview only needs the first visible lines. Limiting the read protects
	// navigation from multi-megabyte logs and generated source files.
	contentBytes, err := io.ReadAll(io.LimitReader(file, maxPreviewBytes))
	if err != nil {
		return fmt.Sprintf("파일을 읽을 수 없습니다: %v", err)
	}

	rawContent := string(contentBytes)
	lines := strings.Split(rawContent, "\n")
	if len(lines) > maxLines {
		rawContent = strings.Join(lines[:maxLines], "\n")
	}

	lexer := lexers.Match(entry.Name)
	if lexer == nil {
		lexer = lexers.Analyse(rawContent)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	style := styles.Get("dracula")
	if style == nil {
		style = styles.Get("monokai")
	}
	if style == nil {
		style = styles.Fallback
	}

	formatter := formatters.Get("terminal16m")
	if formatter == nil {
		formatter = formatters.Get("terminal256")
	}
	if formatter == nil {
		formatter = formatters.Fallback
	}

	iterator, err := lexer.Tokenise(nil, rawContent)
	if err != nil {
		return rawContent
	}

	var buf bytes.Buffer
	err = formatter.Format(&buf, style, iterator)
	if err != nil {
		return rawContent
	}

	// Add high-readability line numbers to formatted output
	highlightedLines := strings.Split(buf.String(), "\n")
	var numberedLines []string
	for i, line := range highlightedLines {
		if i >= maxLines {
			break
		}
		lineNum := fmt.Sprintf("\x1b[38;2;86;95;137m%3d │\x1b[0m ", i+1)
		numberedLines = append(numberedLines, lineNum+line)
	}

	return strings.Join(numberedLines, "\n")
}

func isArchiveExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".tbz2", ".xz", ".txz", ".7z", ".rar", ".deb", ".rpm":
		return true
	default:
		return false
	}
}

func isImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".svg":
		return true
	default:
		return false
	}
}

func previewArchive(path string, maxLines int, maxWidth int) []string {
	var lines []string
	lines = append(lines, "📦 압축 파일 내용 미리보기")
	lines = append(lines, ""+strings.Repeat("─", maxWidth)+"")

	lower := strings.ToLower(path)
	var cmd *exec.Cmd
	if strings.HasSuffix(lower, ".zip") {
		cmd = exec.Command("unzip", "-l", path)
	} else if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		cmd = exec.Command("tar", "-ztvf", path)
	} else if strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tbz2") {
		cmd = exec.Command("tar", "-jtvf", path)
	} else if strings.HasSuffix(lower, ".tar.xz") || strings.HasSuffix(lower, ".txz") {
		cmd = exec.Command("tar", "-Jtvf", path)
	} else if strings.HasSuffix(lower, ".tar") {
		cmd = exec.Command("tar", "-tvf", path)
	} else if strings.HasSuffix(lower, ".7z") || strings.HasSuffix(lower, ".rar") {
		cmd = exec.Command("7z", "l", path)
	}

	if cmd != nil {
		out, err := cmd.Output()
		if err == nil {
			rawLines := strings.Split(string(out), "\n")
			count := 0
			for _, l := range rawLines {
				trimmed := strings.TrimSpace(l)
				if trimmed == "" {
					continue
				}
				if count >= maxLines-4 {
					lines = append(lines, "... (추가 항목 생략) ...")
					break
				}
				lines = append(lines, runewidth.Truncate(trimmed, maxWidth-2, "…"))
				count++
			}
		}
	}
	lines = append(lines, ""+strings.Repeat("─", maxWidth)+"")
	lines = append(lines, "💡 X 키: 현재 폴더에 즉시 압축 해제")
	return lines
}
