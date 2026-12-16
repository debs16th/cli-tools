package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dustin/go-humanize"
)

type FileEntry struct {
	Name      string
	Display   string // Name with control characters made visible (safe to print)
	Path      string
	IsDir     bool
	IsSymlink bool
	IsExec    bool
	Size      int64
	ModTime   time.Time
	Mode      fs.FileMode
	Ext       string
	Icon      string
	GitStatus string

	lowerName string // cached for sorting / filtering
}

func GetFileIcon(ext string, isDir bool, isExec bool) string {
	if isDir {
		return "📁 "
	}
	if isExec {
		return "⚡ "
	}
	switch strings.ToLower(ext) {
	case ".go":
		return "🐹 "
	case ".rs":
		return "🦀 "
	case ".py":
		return "🐍 "
	case ".js", ".mjs", ".cjs":
		return "🟨 "
	case ".ts", ".tsx":
		return "🔷 "
	case ".jsx":
		return "⚛️  "
	case ".html", ".htm":
		return "🌐 "
	case ".css", ".scss", ".sass":
		return "🎨 "
	case ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".env":
		return "⚙️  "
	case ".md", ".markdown":
		return "📝 "
	case ".txt", ".log":
		return "📄 "
	case ".sh", ".zsh", ".bash":
		return "⚡ "
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".svg":
		return "🖼️  "
	case ".zip", ".tar", ".gz", ".tgz", ".7z", ".rar", ".deb", ".rpm", ".xz", ".bz2":
		return "📦 "
	case ".pdf":
		return "📕 "
	case ".mp4", ".mkv", ".mov", ".avi", ".webm":
		return "🎥 "
	case ".mp3", ".wav", ".flac", ".ogg", ".m4a":
		return "🎵 "
	default:
		return "📄 "
	}
}

const gitStatusTimeout = 5 * time.Second

// gitStatusPriority decides which code a directory shows when its children
// have mixed states.
var gitStatusPriority = map[string]int{"U": 6, "M": 5, "A": 4, "D": 4, "R": 4, "?": 1}

// GetGitStatusMap returns a git status code for each immediate child of dir
// (files directly, directories aggregated over their contents).
//
// `git status` always prints paths relative to the repository root, so the
// prefix of dir inside the repo is stripped first; the pathspec "." limits
// the scan to dir's subtree, and -unormal reports an untracked directory as
// one entry instead of walking every file inside it (-uall can take seconds
// in a large tree).
func GetGitStatusMap(dir string) map[string]string {
	statusMap := make(map[string]string)
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()

	prefixCmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-prefix")
	prefixCmd.Dir = dir
	prefixOut, err := prefixCmd.Output()
	if err != nil {
		return statusMap // not a repository (or git missing)
	}
	prefix := strings.TrimSpace(string(prefixOut))

	cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "status",
		"--porcelain=v1", "-z", "-unormal", "--ignore-submodules=dirty", "--", ".")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return statusMap
	}
	parseGitStatusZ(out, prefix, statusMap)
	return statusMap
}

func parseGitStatusZ(out []byte, prefix string, statusMap map[string]string) {
	records := bytes.Split(out, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := string(records[i])
		if len(rec) < 4 {
			continue
		}
		xy := rec[:2]
		relPath := rec[3:]
		if xy[0] == 'R' || xy[0] == 'C' {
			i++ // the original path of a rename/copy follows as its own record
		}

		var code string
		switch {
		case xy == "??":
			code = "?"
		case strings.ContainsAny(xy, "U") || xy == "AA" || xy == "DD":
			code = "U"
		case strings.Contains(xy, "M"):
			code = "M"
		case strings.Contains(xy, "A"):
			code = "A"
		case strings.Contains(xy, "D"):
			code = "D"
		case strings.Contains(xy, "R"), strings.Contains(xy, "C"):
			code = "R"
		default:
			code = strings.TrimSpace(xy)
		}
		if code == "" {
			continue
		}

		if !strings.HasPrefix(relPath, prefix) {
			continue
		}
		relPath = strings.TrimSuffix(strings.TrimPrefix(relPath, prefix), "/")
		if relPath == "" {
			continue
		}
		top := relPath
		if idx := strings.IndexByte(relPath, '/'); idx != -1 {
			top = relPath[:idx]
		}
		if gitStatusPriority[code] > gitStatusPriority[statusMap[top]] {
			statusMap[top] = code
		}
	}
}

// ReadDirEntries lists dir. gitStatus may be nil; git badges are then filled
// in later (asynchronously) by the caller.
func ReadDirEntries(dir string, showHidden bool, sortKey string, sortAsc bool, gitStatus map[string]string) ([]FileEntry, error) {
	// f.ReadDir instead of os.ReadDir: the latter sorts by name, and the
	// listing is sorted again below by the user's sort key anyway.
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return nil, err
	}

	results := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}

		fullPath := filepath.Join(dir, name)
		info, err := e.Info()
		if err != nil {
			continue
		}

		isDir := e.IsDir()
		isSymlink := (info.Mode() & os.ModeSymlink) != 0
		if isSymlink {
			if target, err := os.Stat(fullPath); err == nil {
				isDir = target.IsDir()
			}
		}

		ext := filepath.Ext(name)
		isExec := !isDir && (info.Mode()&0111 != 0)

		results = append(results, FileEntry{
			Name:      name,
			Display:   sanitizeDisplay(name),
			Path:      fullPath,
			IsDir:     isDir,
			IsSymlink: isSymlink,
			IsExec:    isExec,
			Size:      info.Size(),
			ModTime:   info.ModTime(),
			Mode:      info.Mode(),
			Ext:       ext,
			Icon:      GetFileIcon(ext, isDir, isExec),
			GitStatus: gitStatus[name],
			lowerName: strings.ToLower(name),
		})
	}

	sortEntries(results, sortKey, sortAsc)
	return results, nil
}

// sortEntries keeps directories first and breaks ties by name. Names are
// unique within a directory, so this is a total order and the (much cheaper
// than stable) pdqsort is still deterministic. Descending order swaps the
// operands rather than negating the result, so directories stay first.
func sortEntries(results []FileEntry, sortKey string, sortAsc bool) {
	byKey := func(a, b *FileEntry) int {
		switch sortKey {
		case "size":
			if c := cmp.Compare(a.Size, b.Size); c != 0 {
				return c
			}
		case "time":
			if c := a.ModTime.Compare(b.ModTime); c != 0 {
				return c
			}
		case "ext":
			if c := strings.Compare(strings.ToLower(a.Ext), strings.ToLower(b.Ext)); c != 0 {
				return c
			}
		}
		if c := strings.Compare(a.lowerName, b.lowerName); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	}
	slices.SortFunc(results, func(a, b FileEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		if sortAsc {
			return byKey(&a, &b)
		}
		return byKey(&b, &a)
	})
}

func MoveToTrash(paths []string) (int, error) {
	if len(paths) == 0 {
		return 0, nil
	}
	if trashPut, err := exec.LookPath("trash-put"); err == nil {
		args := append([]string{"--"}, paths...)
		if err := exec.Command(trashPut, args...).Run(); err == nil {
			return len(paths), nil
		}
		// trash-put may have moved some paths before failing; only the
		// remaining ones go through the fallback below.
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	trashFilesDir := filepath.Join(home, ".local", "share", "Trash", "files")
	trashInfoDir := filepath.Join(home, ".local", "share", "Trash", "info")
	if err := os.MkdirAll(trashFilesDir, 0700); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(trashInfoDir, 0700); err != nil {
		return 0, err
	}

	successCount := 0
	for _, p := range paths {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			successCount++ // already moved by trash-put
			continue
		}
		baseName := filepath.Base(p)
		targetPath := filepath.Join(trashFilesDir, baseName)
		if _, err := os.Lstat(targetPath); err == nil {
			targetPath = filepath.Join(trashFilesDir, fmt.Sprintf("%s_%d", baseName, time.Now().UnixNano()))
		}
		err := os.Rename(p, targetPath)
		if err != nil {
			// Different filesystem: copy, then remove the original only if
			// the copy fully succeeded.
			if cpErr := exec.Command("cp", "-a", "--", p, targetPath).Run(); cpErr == nil {
				err = os.RemoveAll(p)
			} else {
				_ = os.RemoveAll(targetPath)
				err = fmt.Errorf("%s: %w", baseName, cpErr)
			}
		}
		if err != nil {
			return successCount, err
		}
		// freedesktop.org trash spec: absolute, URL-encoded original path.
		absP, _ := filepath.Abs(p)
		infoPath := filepath.Join(trashInfoDir, filepath.Base(targetPath)+".trashinfo")
		infoContent := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
			(&url.URL{Path: absP}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
		_ = os.WriteFile(infoPath, []byte(infoContent), 0600)
		successCount++
	}
	return successCount, nil
}

// archiveFormat identifies how an archive can be extracted, using the full
// (possibly compound) file name.
type archiveFormat struct {
	suffix  string
	extract func(archive, dest string) *exec.Cmd
	// single marks a compressed single file (not a tar): it is decompressed
	// into dest under its name without the suffix.
	single     string
	listArgs   []string
	listBinary string
}

var archiveFormats = []archiveFormat{
	{suffix: ".tar.gz", listBinary: "tar", listArgs: []string{"-tzvf"}, extract: tarExtract("-xzf")},
	{suffix: ".tgz", listBinary: "tar", listArgs: []string{"-tzvf"}, extract: tarExtract("-xzf")},
	{suffix: ".tar.bz2", listBinary: "tar", listArgs: []string{"-tjvf"}, extract: tarExtract("-xjf")},
	{suffix: ".tbz2", listBinary: "tar", listArgs: []string{"-tjvf"}, extract: tarExtract("-xjf")},
	{suffix: ".tar.xz", listBinary: "tar", listArgs: []string{"-tJvf"}, extract: tarExtract("-xJf")},
	{suffix: ".txz", listBinary: "tar", listArgs: []string{"-tJvf"}, extract: tarExtract("-xJf")},
	{suffix: ".tar", listBinary: "tar", listArgs: []string{"-tvf"}, extract: tarExtract("-xf")},
	{suffix: ".zip", listBinary: "unzip", listArgs: []string{"-l"}, extract: func(a, d string) *exec.Cmd {
		return exec.Command("unzip", "-q", "-o", a, "-d", d)
	}},
	{suffix: ".7z", listBinary: "7z", listArgs: []string{"l"}, extract: sevenZipExtract},
	{suffix: ".rar", listBinary: "7z", listArgs: []string{"l"}, extract: sevenZipExtract},
	{suffix: ".gz", single: "gzip"},
	{suffix: ".bz2", single: "bzip2"},
	{suffix: ".xz", single: "xz"},
}

func tarExtract(flag string) func(a, d string) *exec.Cmd {
	return func(a, d string) *exec.Cmd {
		// --no-same-owner / --no-same-permissions: never let an archive
		// impose ownership or setuid bits, even when run as root.
		return exec.Command("tar", flag, a, "-C", d, "--no-same-owner", "--no-same-permissions")
	}
}

func sevenZipExtract(a, d string) *exec.Cmd {
	return exec.Command("7z", "x", "-y", "-o"+d, "--", a)
}

func findArchiveFormat(name string) *archiveFormat {
	lower := strings.ToLower(name)
	for i := range archiveFormats {
		if strings.HasSuffix(lower, archiveFormats[i].suffix) {
			return &archiveFormats[i]
		}
	}
	return nil
}

// canExtract reports whether ExtractArchive understands name.
func canExtract(name string) bool { return findArchiveFormat(name) != nil }

// archiveBaseName strips the (compound) archive suffix: "x.tar.gz" → "x".
func archiveBaseName(name string) string {
	if f := findArchiveFormat(name); f != nil {
		return name[:len(name)-len(f.suffix)]
	}
	return strings.TrimSuffix(name, filepath.Ext(name))
}

func ExtractArchive(archivePath string, destDir string) error {
	f := findArchiveFormat(archivePath)
	if f == nil {
		return fmt.Errorf("지원되지 않는 압축 형식입니다")
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	if f.single != "" {
		bin, err := exec.LookPath(f.single)
		if err != nil {
			return fmt.Errorf("%s 명령을 찾을 수 없습니다", f.single)
		}
		outName := archiveBaseName(filepath.Base(archivePath))
		outPath := filepath.Join(destDir, outName)
		if _, err := os.Lstat(outPath); err == nil {
			return fmt.Errorf("%s 파일이 이미 있습니다", outName)
		}
		out, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		cmd := exec.Command(bin, "-dc", "--", archivePath)
		cmd.Stdout = out
		runErr := cmd.Run()
		closeErr := out.Close()
		if runErr != nil {
			_ = os.Remove(outPath)
			return runErr
		}
		return closeErr
	}
	cmd := f.extract(archivePath, destDir)
	if cmd.Err != nil { // exec.Command records a failed PATH lookup here
		return fmt.Errorf("%s 명령을 찾을 수 없습니다", cmd.Args[0])
	}
	return runWithStderr(cmd)
}

// runWithStderr runs cmd and folds the last line of its stderr into the error.
func runWithStderr(cmd *exec.Cmd) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if idx := strings.LastIndexByte(msg, '\n'); idx != -1 {
			msg = msg[idx+1:]
		}
		if msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

// uniqueDest returns dstDir/base, or "base copy", "base copy 2", ... when that
// name is taken, so copying never silently overwrites or merges into an
// existing item (and copying into the source's own directory duplicates it).
func uniqueDest(dstDir, base string) string {
	candidate := filepath.Join(dstDir, base)
	if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" { // dotfile such as ".bashrc"
		stem, ext = base, ""
	}
	for i := 1; ; i++ {
		name := stem + " copy" + ext
		if i > 1 {
			name = fmt.Sprintf("%s copy %d%s", stem, i, ext)
		}
		candidate = filepath.Join(dstDir, name)
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
	}
}

// CopyPath copies src (file or directory, recursively) into dstDir,
// preserving permissions and timestamps via `cp -a` (coreutils and BSD).
func CopyPath(src, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return err
	}
	absSrc, _ := filepath.Abs(src)
	absDst, _ := filepath.Abs(dstDir)
	if absDst == absSrc || strings.HasPrefix(absDst, absSrc+string(filepath.Separator)) {
		return fmt.Errorf("폴더를 자기 자신 안으로 복사할 수 없습니다")
	}
	dst := uniqueDest(dstDir, filepath.Base(src))
	return runWithStderr(exec.Command("cp", "-a", "--", src, dst))
}

type Bookmark struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Shortcut string `json:"shortcut"`
}

func GetBookmarksPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "h", "bookmarks.json")
}

func DefaultBookmarks() []Bookmark {
	home, _ := os.UserHomeDir()
	return []Bookmark{
		{Name: "🏠 홈 디렉터리 (~/)", Path: home, Shortcut: "1"},
		{Name: "💼 워크스페이스 (~/works)", Path: filepath.Join(home, "works"), Shortcut: "2"},
		{Name: "⚙️ 설정 디렉터리 (~/.config)", Path: filepath.Join(home, ".config"), Shortcut: "3"},
		{Name: "📥 다운로드 (~/Downloads)", Path: filepath.Join(home, "Downloads"), Shortcut: "4"},
		{Name: "💻 루트 디렉터리 (/)", Path: "/", Shortcut: "5"},
	}
}

func LoadBookmarks() []Bookmark {
	data, err := os.ReadFile(GetBookmarksPath())
	if err != nil {
		bm := DefaultBookmarks()
		SaveBookmarks(bm)
		return bm
	}
	var bms []Bookmark
	if err := json.Unmarshal(data, &bms); err != nil || len(bms) == 0 {
		// Do not overwrite a file we failed to parse: the user may be
		// mid-edit, and replacing it would destroy their bookmarks.
		return DefaultBookmarks()
	}
	return bms
}

// renumberBookmarks keeps the displayed shortcut in step with the 1-9 key
// that actually selects each entry (its position).
func renumberBookmarks(bms []Bookmark) {
	for i := range bms {
		bms[i].Shortcut = fmt.Sprintf("%d", i+1)
	}
}

func SaveBookmarks(bms []Bookmark) {
	bPath := GetBookmarksPath()
	_ = os.MkdirAll(filepath.Dir(bPath), 0755)
	data, err := json.MarshalIndent(bms, "", "  ")
	if err == nil {
		_ = atomicWriteFile(bPath, data, 0644)
	}
}

func GetDiskFreeSpace(path string) string {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return "?"
	}
	freeBytes := uint64(stat.Bavail) * uint64(stat.Bsize)
	return humanize.Bytes(freeBytes)
}

func RelativeTimeString(t time.Time) string {
	diff := time.Since(t)
	if diff < time.Minute {
		return "방금 전"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%d분 전", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%d시간 전", int(diff.Hours()))
	}
	if diff < 48*time.Hour {
		return "어제"
	}
	if diff < 30*24*time.Hour {
		return fmt.Sprintf("%d일 전", int(diff.Hours()/24))
	}
	return t.Format("01월 02일")
}
