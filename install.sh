#!/usr/bin/env bash
set -e

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN_DIR="$HOME/.local/bin"

mkdir -p "$BIN_DIR"

GO_BIN="go"
if ! command -v "$GO_BIN" >/dev/null 2>&1; then
    if [ -x "$HOME/.local/go/bin/go" ]; then
        GO_BIN="$HOME/.local/go/bin/go"
    else
        echo "❌ Error: Go toolchain not found. Please install Go (1.22+) to build h and t." >&2
        exit 1
    fi
fi

echo "==> Building and installing h (File Manager)..."
if [ -d "$DIR/h" ]; then
    cd "$DIR/h"
    "$GO_BIN" build -o h-native .
    ln -sf "$DIR/h/h-native" "$BIN_DIR/h"
fi

echo "==> Building and installing t (tmux Workspace Manager)..."
if [ -d "$DIR/t" ]; then
    cd "$DIR/t"
    "$GO_BIN" build -o t-native .
    ln -sf "$DIR/t/t-native" "$BIN_DIR/t"
fi

echo "✅ All CLI tools installed successfully in $BIN_DIR!"
ls -l "$BIN_DIR/h" "$BIN_DIR/t"
