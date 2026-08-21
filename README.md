# CLI Tools (`h` & `t`)

Sophisticated, luxury Tokyo Night dark pro terminal tools for file navigation and tmux session management.

## 📦 Tools Included

### 1. `h` (HDIR - Native TUI File Manager)
* **Location**: `h/`
* **Features**:
  * Dual-column layout with 24-bit Truecolor syntax highlighting preview
  * Tokyo Night Dark Slate palette (`#1f2335`, `#283457`, `#7dcfff`, `#7aa2f7`)
  * Instant directory navigation (`Enter` on dir), Home jump (`h` / `~`)
  * Vim editor integration on file `Enter`
  * AI Tool launcher (`a`: Claude Code, Codex, AGY)
  * Shell `cd` on exit integration

### 2. `t` (tmux Workspace Manager)
* **Location**: `t/`
* **Features**:
  * 14-frame T-Glyph Quantum Fireworks ASCII animation with neon pulse
  * Quick session switching (`1-9` keys, `Enter`)
  * Modern rounded border modals (`╭─ ─╮`) for new sessions (`n`) and rename (`e`)
  * Command palette (`:`) and detached client control (`t` / `d`)

## 🚀 Installation & Update

To build and link all tools to `~/.local/bin/`:

```bash
./install.sh
```
