package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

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

const (
	maxPreviewBytes  = 256 * 1024
	binarySniffBytes = 8000
)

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

// maxPreviewLineBytes bounds each line handed to the highlighter. Minified
// JS/JSON often sits on a single multi-hundred-KB line; tokenising all of it
// just to display the first ~100 columns made cursor movement stutter.
const maxPreviewLineBytes = 1024

// maxDirPreviewEntries bounds how much of a huge directory (100k+ entries) is
// read just to draw the preview of the highlighted folder.
const maxDirPreviewEntries = 2000

var (
	previewStyle = func() *chroma.Style {
		for _, name := range []string{"dracula", "monokai"} {
			if s := styles.Get(name); s != nil {
				return s
			}
		}
		return styles.Fallback
	}()
	previewFormatter = func() chroma.Formatter {
		for _, name := range []string{"terminal16m", "terminal256"} {
			if f := formatters.Get(name); f != nil {
				return f
			}
		}
		return formatters.Fallback
	}()
)

func GeneratePreview(entry *FileEntry, maxLines int, maxWidth int) string {
	if entry == nil {
		return "선택된 파일이 없습니다."
	}

	if maxWidth < 15 {
		maxWidth = 15
	}

	if entry.IsDir {
		return previewDirectory(entry.Path, maxLines, maxWidth)
	}

	ext := strings.ToLower(entry.Ext)

	// Opening a FIFO blocks until a writer appears and a device can stream
	// forever; never read anything but regular files (or links to them).
	if entry.Mode&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice|os.ModeCharDevice|os.ModeIrregular) != 0 {
		return fmt.Sprintf("🔌 특수 파일 : %s\n🔒 권한 : %s", entry.Display, entry.Mode.String())
	}
	if entry.IsSymlink {
		if st, err := os.Stat(entry.Path); err != nil || !st.Mode().IsRegular() {
			return fmt.Sprintf("🔗 링크 : %s\n(일반 파일을 가리키지 않아 미리보기를 생략합니다)", entry.Display)
		}
	}

	if isImageExt(ext) {
		var lines []string
		lines = append(lines, fmt.Sprintf("🖼️  이미지 파일 : %s", entry.Display))
		lines = append(lines, fmt.Sprintf("📏 파일 용량   : %s (%s)", humanize.Bytes(uint64(entry.Size)), humanize.Comma(entry.Size)+" B"))
		lines = append(lines, fmt.Sprintf("⏱️ 수정 시각   : %s (%s)", entry.ModTime.Format("2006-01-02 15:04:05"), RelativeTimeString(entry.ModTime)))
		lines = append(lines, strings.Repeat("─", maxWidth))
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

	var contentBytes []byte
	isBinary := BinaryExtensions[ext]
	if !isBinary {
		// One open + one bounded read serves both the binary sniff and the
		// text preview. A preview only needs the first visible lines, which
		// protects navigation from multi-megabyte logs.
		file, err := os.Open(entry.Path)
		if err != nil {
			return fmt.Sprintf("파일을 읽을 수 없습니다: %v", err)
		}
		// Only the visible lines are shown, each cut at maxPreviewLineBytes,
		// so there is no point reading (or highlighting) more than that.
		limit := min(int64(maxPreviewBytes), int64(maxLines)*maxPreviewLineBytes+binarySniffBytes)
		contentBytes, err = io.ReadAll(io.LimitReader(file, limit))
		file.Close()
		if err != nil {
			return fmt.Sprintf("파일을 읽을 수 없습니다: %v", err)
		}
		sniff := contentBytes
		if len(sniff) > binarySniffBytes {
			sniff = sniff[:binarySniffBytes]
		}
		isBinary = bytes.IndexByte(sniff, 0) != -1
	}

	if isBinary {
		var lines []string
		extLabel := strings.ToUpper(strings.TrimPrefix(ext, ".")) + " 미디어 파일"
		if ext == "" || !BinaryExtensions[ext] {
			extLabel = "실행형 바이너리 파일"
		}
		lines = append(lines, fmt.Sprintf("🏷️  이름 : %s", entry.Display))
		lines = append(lines, fmt.Sprintf("📦 형식 : %s", extLabel))
		lines = append(lines, fmt.Sprintf("📏 용량 : %s (%s)", humanize.Bytes(uint64(entry.Size)), humanize.Comma(entry.Size)+" B"))
		lines = append(lines, fmt.Sprintf("⏱️ 수정 : %s (%s)", entry.ModTime.Format("2006-01-02 15:04:05"), RelativeTimeString(entry.ModTime)))
		lines = append(lines, fmt.Sprintf("🔒 권한 : %s (%04o)", entry.Mode.String(), entry.Mode.Perm()))
		lines = append(lines, strings.Repeat("─", maxWidth))
		lines = append(lines, "💡 바이너리/미디어 파일입니다.")
		lines = append(lines, "   F2: 상세 정보  │  p: 미리보기 토글")
		return strings.Join(lines, "\n")
	}

	// Keep only the visible lines, each bounded in length, and neutralise
	// control characters: the file is untrusted, and an embedded ESC/CR
	// would otherwise reach the real terminal through the preview pane.
	rawLines := strings.SplitN(string(contentBytes), "\n", maxLines+1)
	if len(rawLines) > maxLines {
		rawLines = rawLines[:maxLines]
	}
	for i, line := range rawLines {
		line = strings.TrimSuffix(line, "\r")
		if len(line) > maxPreviewLineBytes {
			cut := maxPreviewLineBytes
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			line = line[:cut]
		}
		rawLines[i] = sanitizeDisplay(line)
	}
	rawContent := strings.Join(rawLines, "\n")

	lexer := matchLexer(entry.Name)
	if lexer == nil {
		lexer = lexers.Analyse(rawContent)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)

	numbered := func(lines []string) string {
		out := make([]string, 0, len(lines))
		for i, line := range lines {
			if i >= maxLines {
				break
			}
			out = append(out, fmt.Sprintf("\x1b[38;2;86;95;137m%3d │\x1b[0m ", i+1)+line)
		}
		return strings.Join(out, "\n")
	}

	iterator, err := lexer.Tokenise(nil, rawContent)
	if err != nil {
		return numbered(rawLines)
	}
	var buf bytes.Buffer
	if err := previewFormatter.Format(&buf, previewStyle, iterator); err != nil {
		return numbered(rawLines)
	}
	return numbered(strings.Split(buf.String(), "\n"))
}

func previewDirectory(path string, maxLines, maxWidth int) string {
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("디렉터리 접근 오류: %v", err)
	}
	subEntries, err := dir.ReadDir(maxDirPreviewEntries)
	dir.Close()
	if err != nil && err != io.EOF {
		return fmt.Sprintf("디렉터리 접근 오류: %v", err)
	}
	truncated := len(subEntries) == maxDirPreviewEntries
	sort.Slice(subEntries, func(i, j int) bool { return subEntries[i].Name() < subEntries[j].Name() })

	var dirCount, fileCount int
	for _, se := range subEntries {
		if se.IsDir() {
			dirCount++
		} else {
			fileCount++
		}
	}
	more := ""
	if truncated {
		more = "+"
	}

	lines := []string{
		fmt.Sprintf("📁 디렉터리: %d%s개   📄 파일: %d%s개", dirCount, more, fileCount, more),
		strings.Repeat("─", maxWidth),
	}
	limit := maxLines - 3
	if limit > len(subEntries) {
		limit = len(subEntries)
	}
	for i := 0; i < limit; i++ {
		se := subEntries[i]
		icon := "📄 "
		if se.IsDir() {
			icon = "📁 "
		}
		lines = append(lines, icon+runewidth.Truncate(sanitizeDisplay(se.Name()), maxWidth-4, "…"))
	}
	return strings.Join(lines, "\n")
}

func isImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".svg":
		return true
	default:
		return false
	}
}

// canListArchive reports whether the archive's table of contents can be
// previewed (tar/zip/7z families; not single compressed files).
func canListArchive(name string) bool {
	f := findArchiveFormat(name)
	return f != nil && f.listBinary != ""
}

const archiveListTimeout = 5 * time.Second

// previewArchive lists an archive's contents. Listing a compressed tar means
// decompressing the whole stream, which can take seconds, so the model runs
// this through a tea.Cmd rather than on the key-handling path.
func previewArchive(path string, maxLines int, maxWidth int) string {
	lines := []string{"📦 압축 파일 내용 미리보기", strings.Repeat("─", maxWidth)}

	if f := findArchiveFormat(path); f != nil && f.listBinary != "" {
		if _, err := exec.LookPath(f.listBinary); err != nil {
			lines = append(lines, fmt.Sprintf("(%s 명령이 없어 목록을 표시할 수 없습니다)", f.listBinary))
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), archiveListTimeout)
			args := append(append([]string{}, f.listArgs...), path)
			out, err := exec.CommandContext(ctx, f.listBinary, args...).Output()
			cancel()
			if err != nil && len(out) == 0 {
				lines = append(lines, "(목록을 읽을 수 없습니다)")
			}
			count := 0
			for _, l := range strings.Split(string(out), "\n") {
				trimmed := strings.TrimSpace(l)
				if trimmed == "" {
					continue
				}
				if count >= maxLines-4 {
					lines = append(lines, "... (추가 항목 생략) ...")
					break
				}
				lines = append(lines, runewidth.Truncate(sanitizeDisplay(trimmed), maxWidth-2, "…"))
				count++
			}
		}
	}
	lines = append(lines, strings.Repeat("─", maxWidth))
	lines = append(lines, "💡 X 키: 현재 폴더에 즉시 압축 해제")
	return strings.Join(lines, "\n")
}
