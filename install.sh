#!/usr/bin/env bash
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_DIR="$HOME/.local/bin"

mkdir -p "$BIN_DIR"

echo "==> Building and installing h (File Manager)..."
if [ -d "$DIR/h" ]; then
    cd "$DIR/h"
    if command -v go >/dev/null 2>&1; then
        go build -o h-native .
        ln -sf "$DIR/h/h-native" "$BIN_DIR/h"
    elif [ -x "$HOME/.local/go/bin/go" ]; then
        "$HOME/.local/go/bin/go" build -o h-native .
        ln -sf "$DIR/h/h-native" "$BIN_DIR/h"
    else
        ln -sf "$DIR/h/h.py" "$BIN_DIR/h"
    fi
fi

echo "==> Building and installing t (tmux Workspace Manager)..."
if [ -d "$DIR/t" ]; then
    cd "$DIR/t"
    if command -v go >/dev/null 2>&1; then
        go build -o t-native .
        ln -sf "$DIR/t/t-native" "$BIN_DIR/t"
    elif [ -x "$HOME/.local/go/bin/go" ]; then
        "$HOME/.local/go/bin/go" build -o t-native .
        ln -sf "$DIR/t/t-native" "$BIN_DIR/t"
    else
        chmod +x "$DIR/t/tmux-session-picker.py"
        ln -sf "$DIR/t/tmux-session-picker.py" "$BIN_DIR/t"
    fi
fi

echo "✅ All CLI tools installed successfully in $BIN_DIR!"
ls -l "$BIN_DIR/h" "$BIN_DIR/t"
