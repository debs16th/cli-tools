# CLI Tools (`h` & `t`)

Sophisticated, luxury Tokyo Night dark pro terminal tools for ultra-fast file navigation and tmux session management.

## 📦 Tools Included

### 1. `h` (HDIR - Native TUI File Manager)
* **Location**: `h/`
* **Features**:
  * 🎨 **6 Multi-Theme Palettes (`T` key)**: Tokyo Night, Catppuccin Macchiato, Nord, Gruvbox Dark, Dracula, Cyberpunk Neon
  * 🌿 **Git Status Badges**: Real-time git status indicators (`M` Modified, `?` Untracked, `A` Added, `D` Deleted) in file list
  * ⭐ **Directory Bookmarks (`b` key)**: Fast jump (`1-9`/`Enter`), bookmark current folder (`a`), delete (`d`)
  * 📦 **Archive Inspection & 1-Click Extract (`X` / `Enter`)**: Table-of-contents preview and extraction for `.zip`, `.tar.gz`, `.tar.xz`, `.tar.bz2`, `.7z`
  * 🗑️ **Safe Trash (`F8` / `x` / `Del`)**: Dual-mode deletion supporting safe move to Trash (`~/.local/share/Trash` / `trash-put`) and permanent delete
  * 🖼️ **Image & Media Cards**: Terminal preview cards with dimension and format metadata
  * 🛡️ **Binary Dump Protection**: Automatic binary detection prevents terminal corruption
  * 🤖 **AI Tool Launcher (`a`)**: Instant one-key launch for Claude Code, OpenAI Codex, and Antigravity (AGY)
  * 🧭 **Instant Navigation**: Vim keybindings (`j`/`k`/`h`/`l`), Fuzzy search (`/`), Dotfile toggle (`.`)

---

### 2. `t` (tmux Workspace & Project Manager)
* **Location**: `t/`
* **Features**:
  * 📁 **Project & Workspace Auto-Scanner (`Tab` / `w` key)**: Auto-discovers Git repositories and projects in `~/works`, `~` and spins up tmux sessions in 1 click
  * 📺 **Live Terminal Monitor HUD**: Real-time pane screen capture (`tmux capture-pane`) embedded in the AI telemetry dashboard
  * 💫 **3D Holographic 'T' Perspective Animation**: Multi-frame perspective ASCII wireframe
  * ⚡ **Quick Session Switcher (`1-9` keys, `Enter`)**: Jump between workspaces in under 100ms
  * 🪟 **Complete Hierarchy Management**: Sessions ↔ Windows ↔ Panes ↔ Clients navigation
  * ⌘ **Command Palette (`:`)**: Detach (`t`/`d`), mouse toggle, status bar toggle, config reload, and server kill

---

## 🚀 Installation & Build

Run the installation script to compile and link all tools to `~/.local/bin/`:

```bash
./install.sh
```

Ensure `~/.local/bin` is in your `$PATH`:
```bash
export PATH="$HOME/.local/bin:$PATH"
```

## 🛠️ Requirements
* **OS**: Linux / macOS
* **Go**: 1.22+ (for building `h`)
* **Python**: 3.10+ (for `t`)
* **tmux**: 3.0+

