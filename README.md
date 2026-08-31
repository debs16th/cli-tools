# CLI Tools (`h` & `t`)

Ultra-fast, luxury Tokyo Night terminal workspace tools engineered for seamless file management and tmux project orchestration.

---

## 📦 Tools Overview

| Tool | Language / Runtime | Description | Core Capabilities |
| :--- | :--- | :--- | :--- |
| **`h`** | Go (Bubble Tea / Lipgloss) | Native Dual-Pane TUI File Manager | 6 Color Themes, Git Status Badges, Bookmarks, Archive Preview/Extract, Safe Trash, AI Launcher |
| **`t`** | Go (Bubble Tea / Lipgloss) | Two-Pane tmux Workspace Manager | Left selection list, right preview/live terminal, workspace/session connection |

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
- **🤖 AI Tool Launcher & Prompting (`a` key)**: Instant launcher configured via `~/.config/h/ai_tools.json` (Claude Code, OpenAI Codex, Google Antigravity). Supports typing an initial prompt/task directly in the modal, automatic target file/marked files context injection, and fast tool switching (`Tab` / `1-9`).
- **🔎 Recursive Find & Grep (`f` / `F` keys)**: Shells out to `find`/`grep -rn` to search filenames or file contents under the current directory; select a result to jump straight to it.
- **📊 On-Demand Disk Usage (`u` key)**: `du -d 1`-style breakdown of the current directory's immediate children, sorted largest-first with a mini bar chart — computed only when opened, not on every listing.
- **🕘 Shell History Browser (`H` key)**: Reads `~/.bash_history` / `~/.zsh_history`, with live filtering and instant re-run of the selected command in the current directory.
- **⌨️ Real F1–F10 Function Keys**: Midnight Commander-style function-key bar; every bottom-bar action responds to its actual `F1`–`F10` key, not just the number row.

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
| `p` / `P` | Preview Toggle | Show / hide live preview; returns the right pane to preview mode from the terminal |
| `Ctrl+T` | Embedded Terminal | Start (or restart) an interactive shell in the current directory in the right pane |
| `Ctrl+O` | Terminal Focus | Move keyboard input between the file list and the running right-pane terminal |
| `Ctrl+P` | Preview Mode | Return the right pane to file preview without stopping its shell session |
| `.` | Dotfiles Toggle | Show / hide hidden files and folders |
| `a` / `A` | AI Launcher & Prompt | Open AI assistant modal to select tool & enter prompt with context |
| `t` | tmux Switcher | Launch `t` tmux manager directly from `h` |
| `f` | Find (recursive) | Search filenames under the current directory, jump to a result |
| `F` | Grep (recursive) | Search file contents under the current directory (`grep -rn`), jump to a match |
| `u` / `U` | Disk Usage | On-demand `du -d 1` breakdown of the current directory, sorted by size |
| `H` | Shell History | Browse & filter `~/.bash_history` / `~/.zsh_history`, run a command in the current dir |
| `F1` / `?` | Help Modal | Display on-screen keybinding reference guide |
| `F2` / `i` | File Information | Open modal with detailed permissions, Git status, and size |
| `F3` / `v` | View File | Open highlighted file read-only in `$PAGER` (default `less`) |
| `F4` / `e` | Edit File | Open highlighted file in `$EDITOR` (vim/nvim/nano) |
| `F5` / `c` | Copy | Copy marked (or highlighted) items into a destination directory |
| `F6` / `r` | Rename / Move | Rename highlighted file or folder (a different-directory path moves it) |
| `F7` / `n` | New Directory | Create new folder in current directory |
| `F8` / `x` / `Del` | Delete / Trash | Open deletion dialog (`t` toggle trash vs permanent) |
| `F9` / `s` | Sort Mode | Cycle sort order (by Name, Size, Time, Extension) |
| `q` / `Esc` / `F10` | Quit | Exit `h` (saves current directory for shell integration) |

All ten function-key actions above also respond to the real `F1`–`F10` keys (Midnight Commander style), shown live in the bottom key bar.

---

## 🪟 2. `t` (tmux Workspace & Project Manager)

A native Go/Bubble Tea terminal workspace manager for tmux. The left pane is a focused selection list, the right pane is a live preview of the selected target's screen, and selecting an item hands off to a real `tmux attach`/`switch-client` in your actual terminal. It shares `h`'s color palette (`theme.go`) so both tools look like one system.

### 🎨 Key Features
- **📋 List-first navigation**: The left list cycles through **Sessions**, **Workspaces**, **Bookmarks**, and **Recent** with `Tab` / `Shift+Tab`; no persistent feature sidebar competes with the selected item.
- **📁 Project & Workspace Auto-Scanner**: Scans `~/works`, `~/workspace`, `~/projects`, `~/src`, `~` for Git repos, Rust (`Cargo.toml`), Go (`go.mod`), Node (`package.json`), and Python projects. Press `Enter` on any project to launch a tmux session in that path instantly.
- **⭐ Bookmarks & 🕘 Recent**: Pin any session/workspace with `a`, return to it from the list (`d` to remove) — persisted to `~/.config/t/bookmarks.json`. Every successful connection is auto-tracked in the Recent list (`~/.config/t/recent.json`, newest first).
- **📺 Preview → Real Attach**: Moving in the list captures the selected tmux target's screen in the right pane. Press `Enter` to quit `t` and attach to it for real (`switch-client` if you're already inside tmux, `attach-session` otherwise); use `Ctrl+←`/`Ctrl+→` or click a pane to move focus without connecting.
- **⚙️ Contextual list actions**: Create, rename, delete, and bookmark actions apply only to the highlighted item, keeping setup where selection already happens.

### ⌨️ `t` Keyboard Shortcuts

| Keybinding | Scope | Action |
| :--- | :--- | :--- |
| `↑` / `↓` (`j` / `k`) | List | Move the highlighted item and refresh its preview |
| `Tab` / `Shift+Tab` | List | Cycle Sessions / Workspaces / Bookmarks / Recent |
| `Ctrl+←` / `Ctrl+→` | Global | Move focus between list and right preview/terminal without connecting |
| Mouse click | Pane | Move focus to the clicked list or right pane |
| `Ctrl+O` / `Alt+←` | Terminal | Return keyboard focus to the left list (plain arrows stay available to tmux) |
| `Enter` | List | Quit `t` and attach to the selected target for real (`switch-client`/`attach-session`) |
| `a` | Sessions / Workspaces | Bookmark the highlighted session or project |
| `n` | Sessions | Create a session |
| `e` | Sessions | Rename the highlighted session |
| `x` / `X` | Sessions | Delete the highlighted session / all other sessions |
| `d` | Bookmarks | Delete the highlighted bookmark |
| `/` | List | Search the current list |
| `?` | List | Display interactive help |
| `q` | List | Exit `t` |

> `t` was ported from a Python/curses prototype (`t/tmux-session-picker.py`, kept as an install fallback when no Go toolchain is available) to Go/Bubble Tea to match `h`'s stack ahead of a planned future merge of the two tools into one.

---

## 🚀 Installation & Shell Integration

### 1. One-Line Install
Clones the repo to `~/.local/share/cli-tools`, builds the Go native binaries, and links `h` and `t` to `~/.local/bin/`:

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

> Cloned the repo somewhere else? Swap the last path for wherever you cloned it (e.g. `rm -rf ./cli-tools`). This does not remove your config files under `~/.config/h/` or `~/.config/t/` — delete those too if you want a full clean sweep.

---

## ⚙️ Configuration Files

All tools are designed with zero mandatory configuration, but support full customization via standard JSON files:

- **`~/.config/h/bookmarks.json`**: Directory bookmarks managed by `h` (`b` modal)
- **`~/.config/h/ai_tools.json`**: AI assistant launchers used by `h` (`a` modal)
- **`~/.config/t/bookmarks.json`**: Session/project bookmarks managed by `t` (`a` add, `d` delete in the Bookmarks list)
- **`~/.config/t/recent.json`**: Auto-tracked recent connections shown in `t`'s Recent list
- **`~/.tmux.conf`**: Standard tmux configuration referenced by `t` (`:` palette)

---

## 🛠️ Requirements & Compatibility

- **Operating System**: Linux (Ubuntu, Debian, Fedora, Arch, Alpine), macOS (Darwin amd64 / arm64)
- **Go**: 1.22+ (for building `h` and `t` from source; both fall back to their original scripts — `h/h.py`, `t/tmux-session-picker.py` — when no Go toolchain is found)
- **Python**: 3.10+ (only needed for the `t` fallback script above)
- **tmux**: 3.0+
- **`find` / `grep` / `du` / `less`**: standard on Ubuntu and macOS; power `h`'s `f`/`F`/`u`/`F3` shortcuts (each degrades to a clear error message if missing rather than crashing)
