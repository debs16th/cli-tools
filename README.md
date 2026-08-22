# CLI Tools (`h` & `t`)

Ultra-fast, luxury Tokyo Night terminal workspace tools engineered for seamless file management and tmux project orchestration.

---

## 📦 Tools Overview

| Tool | Language / Runtime | Description | Core Capabilities |
| :--- | :--- | :--- | :--- |
| **`h`** | Go (Bubble Tea / Lipgloss) | Native Dual-Pane TUI File Manager | 6 Color Themes, Git Status Badges, Bookmarks, Archive Preview/Extract, Safe Trash, AI Launcher |
| **`t`** | Python 3 (curses / tmux API) | Futuristic tmux Workspace Manager | Workspace Auto-Scanner, Live Pane Screen HUD, 3D ASCII Animation, Detach/Attach, Palette |

---

## 🧭 1. `h` (HDIR - Native Terminal File Manager)

A blazing-fast terminal file manager written in Go with 24-bit TrueColor syntax highlighting, dual-pane preview, Git integration, and modal workflows.

### 🎨 Key Features
- **6 Multi-Theme Palettes (`T` key)**: Tokyo Night (Default), Catppuccin Macchiato, Nord, Gruvbox Dark, Dracula, and Cyberpunk Neon with live preview.
- **🌿 Git Status Badges**: Automatic detection of git repositories in working tree with badges:
  - `[M]` Modified (Orange / Amber)
  - `[?]` Untracked (Lavender / Violet)
  - `[A]` Added / Staged (Soft Mint / Green)
  - `[D]` Deleted (Coral Red)
- **⭐ Directory Bookmarks (`b` key)**: Fast directory jumping using number keys `1-9` or `Enter`, add current directory with `a`, delete with `d`. Saved persistently in `~/.config/h/bookmarks.json`.
- **📦 Archive Preview & 1-Click Extract (`X` / `Enter`)**: Inspect table-of-contents without extracting for `.zip`, `.tar.gz`, `.tar.xz`, `.tar.bz2`, `.tar`, `.7z`. Press `X` to extract into a dedicated directory.
- **🗑️ Safe Trash & Permanent Delete (`F8` / `x` / `Del`)**: Dual-mode deletion modal. Press `t` to toggle between Safe Trash (moves to `~/.local/share/Trash` via `trash-put` or fallback) and permanent deletion (`rm -rf`).
- **🖼️ Image & Media Cards**: Automatic terminal preview card showing image dimensions, color space, and file metadata without rendering garbled text.
- **🛡️ Binary Dump Guard**: Automatically filters raw binary executables/data from dumping into terminal stream.
- **🤖 AI Tool Launcher (`a` key)**: Instant 1-key launcher configured via `~/.config/h/ai_tools.json` (Claude Code, OpenAI Codex, Google Antigravity).

### ⌨️ `h` Keyboard Shortcuts

| Keybinding | Action | Description |
| :--- | :--- | :--- |
| `↑` / `↓` (`k` / `j`) | Cursor Navigation | Move up / down through directory listing |
| `Enter` / `l` / `→` | Open / Enter | Enter folder, open file in `$EDITOR` (vim), or extract archive |
| `Backspace` / `h` / `←` | Parent Directory | Go up one directory level (`..`) |
| `~` | Home Directory | Jump directly to `$HOME` (`~/`) |
| `Space` | Multi-Select | Toggle selection mark (`*`) on highlighted item |
| `b` / `B` | Bookmarks Modal | Open bookmark manager (`1-9` jump, `a` add current dir, `d` delete) |
| `T` | Theme Palette Modal | Switch color themes with real-time preview |
| `X` | Extract Archive | Extract highlighted `.zip` / `.tar.gz` / `.tar.xz` / `.7z` |
| `/` | Fuzzy Search | Real-time filter query across directory contents |
| `p` / `P` | Preview Toggle | Show / hide live syntax highlighting preview pane |
| `.` | Dotfiles Toggle | Show / hide hidden files and folders |
| `a` / `A` | AI Tool Launcher | Open AI assistant modal (Claude / Codex / AGY) |
| `t` | tmux Switcher | Launch `t` tmux manager directly from `h` |
| `F1` / `?` | Help Modal | Display on-screen keybinding reference guide |
| `F2` / `i` | File Information | Open modal with detailed permissions, Git status, and size |
| `F4` / `e` | Edit File | Open highlighted file in `$EDITOR` (vim/nvim/nano) |
| `F6` / `r` | Rename | Rename highlighted file or folder |
| `F7` / `n` | New Directory | Create new folder in current directory |
| `F8` / `x` / `Del` | Delete / Trash | Open deletion dialog (`t` toggle trash vs permanent) |
| `F9` / `s` | Sort Mode | Cycle sort order (by Name, Size, Time, Extension) |
| `q` / `Esc` / `F10` | Quit | Exit `h` (saves current directory for shell integration) |

---

## 🪟 2. `t` (tmux Workspace & Project Manager)

A futuristic terminal workspace manager for tmux featuring an AI telemetry HUD dashboard, real-time pane screen capture, 3D holographic ASCII perspective animation, and project auto-discovery.

### 🎨 Key Features
- **📁 Project & Workspace Auto-Scanner (`Tab` / `w` key)**: Scans `~/works`, `~/projects`, `~` for Git repos, Rust (`Cargo.toml`), Go (`go.mod`), Node (`package.json`), and Python projects. Press `Enter` on any project to launch a tmux session in that path instantly.
- **📺 Live Terminal Monitor HUD**: Real-time pane screen capture (`tmux capture-pane`) embedded in the AI telemetry dashboard, letting you inspect running logs and outputs before connecting.
- **💫 3D Holographic 'T' Perspective Wireframe**: 14-frame ASCII wireframe rotation with responsive sizing.
- **⚡ Fast Workspace Switcher (`1-9` keys)**: Instant connection to running tmux sessions.
- **🪟 Full Hierarchy Navigation**: Deep dive into `Sessions ➔ Windows ➔ Panes ➔ Clients`.
- **⌘ Command Palette (`:`)**: Detach current client (`t`/`d`), toggle mouse mode, toggle status bar, toggle renumbering, reload `~/.tmux.conf`, and kill server.

### ⌨️ `t` Keyboard Shortcuts

| Keybinding | Scope | Action |
| :--- | :--- | :--- |
| `1` ~ `9` | Sessions | Fast 1-key attach to session by index |
| `Tab` / `w` | Global | Toggle between **Sessions** and **Project Workspaces** scanner |
| `Enter` | Global | Connect to session / workspace / window / pane |
| `n` | Sessions / Windows | Create new session or new window |
| `e` | Sessions / Windows / Panes | Rename session, window, or pane title |
| `x` / `X` | Sessions / Windows / Panes | Kill selected target or kill all other targets |
| `g` | Sessions | Duplicate session into grouped session |
| `t` / `d` | Global | Detach current client from tmux session |
| `→` / `Space` | Sessions / Windows | Drill down into child windows or child panes |
| `←` / `Backspace` | Windows / Panes | Navigate back to parent session or window |
| `v` / `h` | Panes | Split pane horizontally (`v`) or vertically (`h`) |
| `z` | Panes | Toggle pane zoom (`[ZOOM]`) |
| `H` / `J` / `K` / `L` | Panes | Resize pane boundaries in 5-cell increments |
| `[` | Panes | Enter tmux copy mode |
| `y` | Panes | Copy pane contents to system clipboard |
| `:` | Global | Open Command Palette |
| `/` | Global | Search items by name or command |
| `?` | Global | Display interactive help overlay |
| `q` | Global | Exit `t` |

---

## 🚀 Installation & Shell Integration

### 1. One-Line Install
Clones the repo to `~/.local/share/cli-tools`, builds the Go native binary, and links `h` and `t` to `~/.local/bin/`:

```bash
git clone https://github.com/debs16th/cli-tools.git ~/.local/share/cli-tools && bash ~/.local/share/cli-tools/install.sh
```

Already have the repo cloned somewhere else? Just run the installer from inside it instead:

```bash
./install.sh
```

### 2. Shell Configuration (`~/.bashrc` or `~/.zshrc`)
Add the following snippet to your shell configuration file to enable **automatic `cd` on exit** when using `h`:

```bash
# Ensure ~/.local/bin is in PATH
export PATH="$HOME/.local/bin:$PATH"

# h: cd to last visited directory on exit
function h() {
    local cwd_file
    cwd_file="$(mktemp -t h_cwd.XXXXXX)"
    
    # Run h with cwd tracking
    command h --cwd-file="$cwd_file" "$@"
    
    if [ -f "$cwd_file" ]; then
        local target_dir
        target_dir="$(cat "$cwd_file")"
        rm -f "$cwd_file"
        if [ -n "$target_dir" ] && [ "$target_dir" != "$PWD" ] && [ -d "$target_dir" ]; then
            cd "$target_dir" || return
        fi
    fi
}
```

### 3. One-Line Uninstall
Removes the `h` and `t` symlinks from `~/.local/bin/` and deletes the cloned repo at `~/.local/share/cli-tools`:

```bash
rm -f ~/.local/bin/h ~/.local/bin/t && rm -rf ~/.local/share/cli-tools
```

> Cloned the repo somewhere else? Swap the last path for wherever you cloned it (e.g. `rm -rf ./cli-tools`). This does not remove your config files under `~/.config/h/` — delete that too if you want a full clean sweep.

---

## ⚙️ Configuration Files

All tools are designed with zero mandatory configuration, but support full customization via standard JSON files:

- **`~/.config/h/bookmarks.json`**: Directory bookmarks managed by `h` (`b` modal)
- **`~/.config/h/ai_tools.json`**: AI assistant launchers used by `h` (`a` modal)
- **`~/.tmux.conf`**: Standard tmux configuration referenced by `t` (`:` palette)

---

## 🛠️ Requirements & Compatibility

- **Operating System**: Linux (Ubuntu, Debian, Fedora, Arch, Alpine), macOS (Darwin amd64 / arm64)
- **Go**: 1.22+ (for building `h` from source)
- **Python**: 3.10+ (for running `t`)
- **tmux**: 3.0+


