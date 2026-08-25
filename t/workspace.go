package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScanWorkspaces ports Python's scan_workspaces() exactly: under the four
// named roots every non-hidden immediate subdirectory qualifies; under the
// home directory itself, only directories that look like actual projects
// (.git/package.json/go.mod/Cargo.toml directly inside) qualify.
func ScanWorkspaces() []Item {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	roots := []string{
		filepath.Join(home, "works"),
		filepath.Join(home, "workspace"),
		filepath.Join(home, "projects"),
		filepath.Join(home, "src"),
		home,
	}

	var found []Item
	seen := make(map[string]bool)

	for _, root := range roots {
		info, statErr := os.Stat(root)
		if statErr != nil || !info.IsDir() {
			continue
		}
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			p := filepath.Join(root, entry.Name())
			resolved, resolveErr := filepath.EvalSymlinks(p)
			if resolveErr != nil {
				resolved = p
			}
			if seen[resolved] {
				continue
			}
			isProject := pathExists(filepath.Join(p, ".git")) ||
				pathExists(filepath.Join(p, "package.json")) ||
				pathExists(filepath.Join(p, "go.mod")) ||
				pathExists(filepath.Join(p, "Cargo.toml"))
			if !isProject && root == home {
				continue
			}
			seen[resolved] = true

			tag := "📂 Git"
			switch {
			case pathExists(filepath.Join(p, "Cargo.toml")):
				tag = "🦀 Rust"
			case pathExists(filepath.Join(p, "go.mod")):
				tag = "🐹 Go"
			case pathExists(filepath.Join(p, "package.json")):
				tag = "📦 Node"
			case pathExists(filepath.Join(p, "pyproject.toml")) || pathExists(filepath.Join(p, "requirements.txt")):
				tag = "🐍 Python"
			}
			found = append(found, Item{Kind: "workspaces", Key: resolved, Name: entry.Name(), Active: false, Fields: []string{resolved, tag}})
		}
	}

	sort.Slice(found, func(i, j int) bool {
		return strings.ToLower(found[i].Name) < strings.ToLower(found[j].Name)
	})
	return found
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
