package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/dustin/go-humanize"
)

type FileEntry struct {
	Name      string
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

func GetGitStatusMap(dir string) map[string]string {
	statusMap := make(map[string]string)
	cmd := exec.Command("git", "status", "--porcelain=v1", "-uall")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return statusMap
	}

	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		if len(line) < 4 {
			continue
		}
		rawStatus := strings.TrimSpace(line[:2])
		relPath := strings.TrimSpace(line[3:])
		if strings.Contains(relPath, " -> ") {
			parts := strings.Split(relPath, " -> ")
			relPath = parts[len(parts)-1]
		}
		relPath = strings.Trim(relPath, "\"")

		var statusCode string
		if strings.Contains(rawStatus, "M") {
			statusCode = "M"
		} else if strings.Contains(rawStatus, "?") {
			statusCode = "?"
		} else if strings.Contains(rawStatus, "A") {
			statusCode = "A"
		} else if strings.Contains(rawStatus, "D") {
			statusCode = "D"
		} else if strings.Contains(rawStatus, "R") {
			statusCode = "R"
		} else {
			statusCode = rawStatus
		}

		slashIdx := strings.Index(relPath, "/")
		if slashIdx != -1 {
			topName := relPath[:slashIdx]
			if _, exists := statusMap[topName]; !exists {
				statusMap[topName] = statusCode
			}
		}
		statusMap[relPath] = statusCode
		statusMap[filepath.Base(relPath)] = statusCode
	}
	return statusMap
}

func ReadDirEntries(dir string, showHidden bool, sortKey string, sortAsc bool, gitStatus map[string]string) ([]FileEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	if gitStatus == nil {
		gitStatus = GetGitStatusMap(dir)
	}

	var results []FileEntry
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

		gStatus := gitStatus[name]

		results = append(results, FileEntry{
			Name:      name,
			Path:      fullPath,
			IsDir:     isDir,
			IsSymlink: isSymlink,
			IsExec:    isExec,
			Size:      info.Size(),
			ModTime:   info.ModTime(),
			Mode:      info.Mode(),
			Ext:       ext,
			Icon:      GetFileIcon(ext, isDir, isExec),
			GitStatus: gStatus,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		// Directories always come first
		if results[i].IsDir != results[j].IsDir {
			return results[i].IsDir
		}

		var less bool
		switch sortKey {
		case "size":
			less = results[i].Size < results[j].Size
		case "time":
			less = results[i].ModTime.Before(results[j].ModTime)
		case "ext":
			less = strings.ToLower(results[i].Ext) < strings.ToLower(results[j].Ext)
		default: // "name"
			less = strings.ToLower(results[i].Name) < strings.ToLower(results[j].Name)
		}

		if sortAsc {
			return less
		}
		return !less
	})

	return results, nil
}

func MoveToTrash(paths []string) (int, error) {
	if len(paths) == 0 {
		return 0, nil
	}
	if trashPut, err := exec.LookPath("trash-put"); err == nil {
		args := append([]string{}, paths...)
		cmd := exec.Command(trashPut, args...)
		if err := cmd.Run(); err == nil {
			return len(paths), nil
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	trashFilesDir := filepath.Join(home, ".local", "share", "Trash", "files")
	trashInfoDir := filepath.Join(home, ".local", "share", "Trash", "info")
	_ = os.MkdirAll(trashFilesDir, 0755)
	_ = os.MkdirAll(trashInfoDir, 0755)

	successCount := 0
	for _, p := range paths {
		baseName := filepath.Base(p)
		targetPath := filepath.Join(trashFilesDir, baseName)
		if _, err := os.Stat(targetPath); err == nil {
			targetPath = filepath.Join(trashFilesDir, fmt.Sprintf("%s_%d", baseName, time.Now().UnixNano()))
		}
		err := os.Rename(p, targetPath)
		if err != nil {
			if cmdErr := exec.Command("cp", "-a", p, targetPath).Run(); cmdErr == nil {
				_ = os.RemoveAll(p)
				err = nil
			}
		}
		if err == nil {
			infoPath := filepath.Join(trashInfoDir, filepath.Base(targetPath)+".trashinfo")
			infoContent := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", p, time.Now().Format("2006-01-02T15:04:05"))
			_ = os.WriteFile(infoPath, []byte(infoContent), 0644)
			successCount++
		} else {
			return successCount, err
		}
	}
	return successCount, nil
}

func ExtractArchive(archivePath string, destDir string) error {
	_ = os.MkdirAll(destDir, 0755)
	lower := strings.ToLower(archivePath)
	if strings.HasSuffix(lower, ".zip") {
		cmd := exec.Command("unzip", "-q", "-o", archivePath, "-d", destDir)
		return cmd.Run()
	}
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		cmd := exec.Command("tar", "-xzf", archivePath, "-C", destDir)
		return cmd.Run()
	}
	if strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tbz2") {
		cmd := exec.Command("tar", "-xjf", archivePath, "-C", destDir)
		return cmd.Run()
	}
	if strings.HasSuffix(lower, ".tar.xz") || strings.HasSuffix(lower, ".txz") {
		cmd := exec.Command("tar", "-xJf", archivePath, "-C", destDir)
		return cmd.Run()
	}
	if strings.HasSuffix(lower, ".tar") {
		cmd := exec.Command("tar", "-xf", archivePath, "-C", destDir)
		return cmd.Run()
	}
	if strings.HasSuffix(lower, ".7z") || strings.HasSuffix(lower, ".rar") {
		if p7z, err := exec.LookPath("7z"); err == nil {
			cmd := exec.Command(p7z, "x", "-y", archivePath, "-o"+destDir)
			return cmd.Run()
		}
	}
	return fmt.Errorf("지원되지 않는 압축 형식이거나 필수 도구가 설치되지 않았습니다.")
}

// CopyPath copies src (file or directory, recursively) into dstDir,
// preserving its base name, permissions and timestamps. Shells out to
// `cp -a`, which is available on both Linux (coreutils) and macOS (BSD).
func CopyPath(src, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return err
	}
	dst := filepath.Join(dstDir, filepath.Base(src))
	return exec.Command("cp", "-a", src, dst).Run()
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
	bPath := GetBookmarksPath()
	data, err := os.ReadFile(bPath)
	if err != nil {
		bm := DefaultBookmarks()
		SaveBookmarks(bm)
		return bm
	}
	var bms []Bookmark
	if err := json.Unmarshal(data, &bms); err != nil || len(bms) == 0 {
		bm := DefaultBookmarks()
		SaveBookmarks(bm)
		return bm
	}
	return bms
}

func SaveBookmarks(bms []Bookmark) {
	bPath := GetBookmarksPath()
	_ = os.MkdirAll(filepath.Dir(bPath), 0755)
	data, err := json.MarshalIndent(bms, "", "  ")
	if err == nil {
		_ = os.WriteFile(bPath, data, 0644)
	}
}

func GetDiskFreeSpace(path string) string {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return "?"
	}
	freeBytes := stat.Bavail * uint64(stat.Bsize)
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
