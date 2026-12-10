package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Bookmark mirrors h/fs.go's Bookmark shape exactly ({Name,Path,Shortcut})
// so the two tools' config files stay structurally interchangeable ahead
// of the Phase-2 merge.
type Bookmark struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Shortcut string `json:"shortcut"`
}

// RecentEntry is a new-this-phase sidebar category: the last N
// sessions/workspaces connected to, most-recent-first.
type RecentEntry struct {
	Kind     string    `json:"kind"` // "sessions" | "workspaces"
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	LastUsed time.Time `json:"last_used"`
}

const maxRecent = 20

func configDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "t")
}

func GetBookmarksPath() string { return filepath.Join(configDir(), "bookmarks.json") }
func GetRecentPath() string    { return filepath.Join(configDir(), "recent.json") }

func LoadBookmarks() []Bookmark {
	data, err := os.ReadFile(GetBookmarksPath())
	if err != nil {
		return []Bookmark{}
	}
	var bms []Bookmark
	if err := json.Unmarshal(data, &bms); err != nil {
		return []Bookmark{}
	}
	return bms
}

func SaveBookmarks(bms []Bookmark) {
	if bms == nil {
		bms = []Bookmark{}
	}
	path := GetBookmarksPath()
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	if data, err := json.MarshalIndent(bms, "", "  "); err == nil {
		_ = atomicWriteFile(path, data, 0644)
	}
}

func LoadRecent() []RecentEntry {
	data, err := os.ReadFile(GetRecentPath())
	if err != nil {
		return []RecentEntry{}
	}
	var entries []RecentEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return []RecentEntry{}
	}
	return entries
}

func SaveRecent(entries []RecentEntry) {
	if entries == nil {
		entries = []RecentEntry{}
	}
	path := GetRecentPath()
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	if data, err := json.MarshalIndent(entries, "", "  "); err == nil {
		_ = atomicWriteFile(path, data, 0644)
	}
}

// atomicWriteFile writes via a temp file + rename so a crash or a concurrent
// t instance never leaves a truncated, unparseable config behind.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Chmod(perm)
	if err := tmp.Close(); werr == nil && cerr == nil {
		werr = err
	}
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(name, path)
	}
	if werr != nil {
		os.Remove(name)
	}
	return werr
}

// RecordRecent pushes a new entry to the front, de-duplicating by
// Kind+Key, capped at maxRecent. Callers are responsible for persisting
// the result via SaveRecent.
func RecordRecent(entries []RecentEntry, kind, key, name string) []RecentEntry {
	filtered := make([]RecentEntry, 0, len(entries))
	for _, e := range entries {
		if e.Kind == kind && e.Key == key {
			continue
		}
		filtered = append(filtered, e)
	}
	updated := append([]RecentEntry{{Kind: kind, Key: key, Name: name, LastUsed: time.Now()}}, filtered...)
	if len(updated) > maxRecent {
		updated = updated[:maxRecent]
	}
	return updated
}
