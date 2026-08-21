package main

import (
	"fmt"
	"io/fs"
	"os"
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
	case ".zip", ".tar", ".gz", ".7z", ".rar", ".deb", ".rpm":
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

func ReadDirEntries(dir string, showHidden bool, sortKey string, sortAsc bool) ([]FileEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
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
