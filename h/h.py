#!/usr/bin/env python3
"""HDIR (H 파일 매니저) v0.1 - Modern Cybernetic Keyboard-First Terminal File Manager."""
from __future__ import annotations

import os
# Curses escape sequence delay to 25ms so Esc key is recognized immediately without 1s lag
os.environ.setdefault("ESCDELAY", "25")

import curses
import pwd
import grp
import shutil
import stat
import subprocess
import sys
import time
import unicodedata
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path


def cell_width(text: str) -> int:
    return sum(
        0 if unicodedata.combining(c) or unicodedata.category(c) in ("Mn", "Me")
        else 2 if unicodedata.east_asian_width(c) in ("W", "F")
        else 1
        for c in text
    )


def clip(text: str, width: int) -> str:
    output, used = "", 0
    for char in text:
        size = cell_width(char)
        if used + size > width:
            break
        output, used = output + char, used + size
    return output


def fit(text: str, width: int, align: str = "left") -> str:
    value = clip(text, width)
    pad = max(0, width - cell_width(value))
    if align == "right":
        return " " * pad + value
    if align == "center":
        left = pad // 2
        return " " * left + value + " " * (pad - left)
    return value + " " * pad


def format_size(size_bytes: int) -> str:
    if size_bytes < 1024:
        return f"{size_bytes} B"
    for unit in ("KB", "MB", "GB", "TB"):
        size_bytes /= 1024.0
        if size_bytes < 1024.0 or unit == "TB":
            return f"{size_bytes:.1f} {unit}"
    return f"{size_bytes:.1f} TB"


def relative_time(mtime: float) -> str:
    if not mtime:
        return ""
    diff = time.time() - mtime
    if diff < 60:
        return "방금 전"
    if diff < 3600:
        return f"{int(diff // 60)}분 전"
    if diff < 86400:
        return f"{int(diff // 3600)}시간 전"
    if diff < 172800:
        return "어제"
    if diff < 86400 * 30:
        return f"{int(diff // 86400)}일 전"
    dt = datetime.fromtimestamp(mtime)
    return dt.strftime("%m월 %d일")


@dataclass
class FileEntry:
    name: str
    path: Path
    is_dir: bool
    is_symlink: bool
    size: int
    mtime: float
    mode: int
    ext: str
    is_exec: bool


@dataclass(frozen=True)
class ThemeColors:
    border: int
    header: int
    accent: int
    dir_color: int
    exec_color: int
    archive_color: int
    media_color: int
    code_color: int
    doc_color: int
    hidden_color: int
    selected: int
    marked: int
    status_bar: int
    preview_bg: int
    pill_num: int
    pill_label: int
    warning: int
    danger: int


FILE_ICONS = {
    ".py": "🐍 ",
    ".js": "🟨 ",
    ".mjs": "🟨 ",
    ".ts": "🔷 ",
    ".tsx": "🔷 ",
    ".jsx": "⚛️  ",
    ".rs": "🦀 ",
    ".go": "🐹 ",
    ".c": "🇨 ",
    ".cpp": "➕ ",
    ".h": "📑 ",
    ".html": "🌐 ",
    ".css": "🎨 ",
    ".json": "⚙️  ",
    ".yaml": "⚙️  ",
    ".yml": "⚙️  ",
    ".toml": "⚙️  ",
    ".ini": "⚙️  ",
    ".conf": "⚙️  ",
    ".sh": "⚡ ",
    ".zsh": "⚡ ",
    ".bash": "⚡ ",
    ".md": "📝 ",
    ".txt": "📄 ",
    ".pdf": "📕 ",
    ".zip": "📦 ",
    ".tar": "📦 ",
    ".gz": "📦 ",
    ".7z": "📦 ",
    ".rar": "📦 ",
    ".png": "🖼️  ",
    ".jpg": "🖼️  ",
    ".jpeg": "🖼️  ",
    ".svg": "🎨 ",
    ".gif": "🎞️  ",
    ".mp4": "🎥 ",
    ".mkv": "🎥 ",
    ".mov": "🎥 ",
    ".mp3": "🎵 ",
    ".wav": "🎵 ",
    ".flac": "🎵 ",
}


DEFAULT_AI_TOOLS = [
    {
        "name": "Claude Code",
        "command": "claude --dangerously-skip-permissions",
        "icon": "🟣",
        "desc": "Anthropic Claude Code CLI"
    },
    {
        "name": "Codex",
        "command": "codex --dangerously-bypass-approvals-and-sandbox",
        "icon": "🟢",
        "desc": "OpenAI Codex CLI"
    },
    {
        "name": "Antigravity (AGY)",
        "command": "agy --dangerously-skip-permissions",
        "icon": "🔵",
        "desc": "Google DeepMind Antigravity CLI"
    }
]

def load_ai_tools() -> list[dict[str, str]]:
    config_file = Path("~/.config/h/ai_tools.json").expanduser()
    if config_file.exists():
        try:
            with open(config_file, "r", encoding="utf-8") as f:
                data = json.load(f)
                if isinstance(data, list) and data:
                    return data
        except Exception:
            pass
    save_ai_tools(DEFAULT_AI_TOOLS)
    return [dict(t) for t in DEFAULT_AI_TOOLS]


def save_ai_tools(tools: list[dict[str, str]]) -> None:
    config_file = Path("~/.config/h/ai_tools.json").expanduser()
    config_file.parent.mkdir(parents=True, exist_ok=True)
    try:
        with open(config_file, "w", encoding="utf-8") as f:
            json.dump(tools, f, indent=2, ensure_ascii=False)
    except Exception:
        pass


def run_interactive_command(cmd: str, cwd: Path) -> None:
    """Safely suspend curses, run an interactive CLI with full TTY control, and resume curses."""
    curses.def_prog_mode()
    curses.endwin()
    try:
        env = os.environ.copy()
        user_bins = ["/home/justin/.local/bin", "/home/justin/.npm-global/bin", "/usr/local/bin"]
        p = env.get("PATH", "")
        env["PATH"] = ":".join(user_bins) + ":" + p
        shell = env.get("SHELL", "/bin/zsh" if os.path.exists("/bin/zsh") else "/bin/bash")
        subprocess.run([shell, "-c", cmd], cwd=str(cwd), env=env)
    except Exception as e:
        print(f"\n[h] 실행 오류: {e}")
        time.sleep(2)
    finally:
        curses.reset_prog_mode()
        curses.curs_set(0)


def get_entry(path: Path) -> FileEntry:
    try:
        st = os.lstat(path)
        is_symlink = stat.S_ISLNK(st.st_mode)
        target_stat = path.stat() if (is_symlink and path.exists()) else st
        is_dir = stat.S_ISDIR(target_stat.st_mode)
        is_exec = bool(target_stat.st_mode & (stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)) and not is_dir
        return FileEntry(
            name=path.name,
            path=path,
            is_dir=is_dir,
            is_symlink=is_symlink,
            size=target_stat.st_size if not is_dir else 0,
            mtime=target_stat.st_mtime,
            mode=target_stat.st_mode,
            ext=path.suffix.lower() if not is_dir else "",
            is_exec=is_exec,
        )
    except Exception:
        return FileEntry(
            name=path.name,
            path=path,
            is_dir=path.is_dir() if path.exists() else False,
            is_symlink=path.is_symlink(),
            size=0,
            mtime=0.0,
            mode=0,
            ext=path.suffix.lower(),
            is_exec=False,
        )


def read_directory(current_dir: Path, show_hidden: bool, sort_key: str, sort_rev: bool) -> list[FileEntry]:
    entries: list[FileEntry] = []
    try:
        with os.scandir(current_dir) as it:
            for item in it:
                if not show_hidden and item.name.startswith("."):
                    continue
                entries.append(get_entry(Path(item.path)))
    except PermissionError:
        pass
    except Exception:
        pass

    def sort_fn(e: FileEntry):
        if sort_key == "name":
            return (0 if e.is_dir else 1, e.name.lower())
        if sort_key == "ext":
            return (0 if e.is_dir else 1, e.ext, e.name.lower())
        if sort_key == "size":
            return (0 if e.is_dir else 1, e.size)
        if sort_key == "mtime":
            return (0 if e.is_dir else 1, e.mtime)
        return (0 if e.is_dir else 1, e.name.lower())

    entries.sort(key=sort_fn, reverse=sort_rev)
    return entries


def put(win, row: int, col: int, text: str, style: int = 0) -> None:
    height, width = win.getmaxyx()
    if not (0 <= row < height and 0 <= col < width):
        return
    max_len = width - col
    if max_len <= 0:
        return
    if row == height - 1 and col + cell_width(text) >= width:
        text = clip(text, max_len - 1)
    else:
        text = clip(text, max_len)
    try:
        win.addstr(row, col, text, style)
    except curses.error:
        pass


def setup_theme() -> ThemeColors:
    curses.start_color()
    curses.use_default_colors()
    pairs = [
        (1, curses.COLOR_CYAN, -1),                   # border & brand
        (2, curses.COLOR_BLACK, curses.COLOR_CYAN),    # selected pill
        (3, curses.COLOR_BLUE, -1),                    # dir
        (4, curses.COLOR_GREEN, -1),                   # exec / live
        (5, curses.COLOR_MAGENTA, -1),                 # archive / special
        (6, curses.COLOR_YELLOW, -1),                  # media / warning
        (7, curses.COLOR_WHITE, -1),                   # doc
        (8, curses.COLOR_WHITE, curses.COLOR_BLACK),   # dim / hidden
        (9, curses.COLOR_BLACK, curses.COLOR_YELLOW),  # marked
        (10, curses.COLOR_BLACK, curses.COLOR_WHITE),  # status pill
        (11, curses.COLOR_RED, -1),                    # danger
    ]
    for num, fg, bg in pairs:
        try:
            curses.init_pair(num, fg, bg)
        except curses.error:
            pass

    return ThemeColors(
        border=curses.color_pair(1) | curses.A_DIM,
        header=curses.color_pair(1) | curses.A_BOLD,
        accent=curses.color_pair(1) | curses.A_BOLD,
        dir_color=curses.color_pair(1) | curses.A_BOLD,
        exec_color=curses.color_pair(4) | curses.A_BOLD,
        archive_color=curses.color_pair(5) | curses.A_BOLD,
        media_color=curses.color_pair(6) | curses.A_BOLD,
        code_color=curses.color_pair(4),
        doc_color=curses.color_pair(7),
        hidden_color=curses.A_DIM,
        selected=curses.color_pair(2) | curses.A_BOLD,
        marked=curses.color_pair(9) | curses.A_BOLD,
        status_bar=curses.color_pair(10),
        preview_bg=curses.color_pair(7),
        pill_num=curses.color_pair(1) | curses.A_BOLD,
        pill_label=curses.A_DIM,
        warning=curses.color_pair(6) | curses.A_BOLD,
        danger=curses.color_pair(11) | curses.A_BOLD,
    )


def entry_icon_and_color(entry: FileEntry, theme: ThemeColors) -> tuple[str, int]:
    if entry.name.startswith("."):
        return "🔒 ", theme.hidden_color
    if entry.is_dir:
        return "📁 ", theme.dir_color
    if entry.is_exec:
        return "⚡ ", theme.exec_color

    icon = FILE_ICONS.get(entry.ext, "📄 ")
    if entry.ext in (".zip", ".tar", ".gz", ".7z", ".rar", ".deb", ".rpm"):
        return icon, theme.archive_color
    if entry.ext in (".jpg", ".jpeg", ".png", ".gif", ".mp4", ".mkv", ".mp3", ".wav"):
        return icon, theme.media_color
    if entry.ext in (".py", ".js", ".ts", ".jsx", ".tsx", ".rs", ".go", ".c", ".cpp", ".html", ".css", ".json", ".yaml", ".sh"):
        return icon, theme.code_color
    return icon, theme.doc_color


def prompt_text(win, title: str, label: str, default: str = "") -> str | None:
    curses.curs_set(1)
    win.timeout(-1)  # Blocking wait for user text input
    value = default
    try:
        while True:
            height, width = win.getmaxyx()
            top = max(1, height // 2 - 3)
            box_width = min(68, width - 4)
            left = max(2, (width - box_width) // 2)

            theme = setup_theme()
            for r in range(5):
                put(win, top + r, left, " " * box_width, theme.selected)
            put(win, top, left, "╭" + "─" * (box_width - 2) + "╮", theme.header)
            put(win, top + 1, left, "│" + fit(f" ✨ {title} ", box_width - 2, "center") + "│", theme.header)

            label_str = f" {label}: "
            avail_w = max(4, box_width - 2 - cell_width(label_str) - 1)
            input_disp = clip(value, avail_w)
            line_body = label_str + input_disp
            put(win, top + 2, left, "│" + fit(line_body, box_width - 2) + "│", theme.header)

            put(win, top + 3, left, "│" + fit(" Enter 확인 · Esc 취소 ", box_width - 2, "center") + "│", theme.header)
            put(win, top + 4, left, "╰" + "─" * (box_width - 2) + "╯", theme.header)

            cursor_col = min(left + box_width - 3, left + 1 + cell_width(label_str) + cell_width(input_disp))
            try:
                win.move(top + 2, cursor_col)
            except curses.error:
                pass
            win.refresh()

            try:
                key = win.get_wch()
            except curses.error:
                continue

            if key in ("\n", "\r", curses.KEY_ENTER):
                return value.strip()
            if key in ("\x1b", 27):
                return None
            if key in ("\b", "\x7f", curses.KEY_BACKSPACE, 263, 127):
                value = value[:-1]
            elif key == "\x15":
                value = ""
            elif isinstance(key, str) and key.isprintable():
                if len(value) < 200:
                    value += key
    finally:
        curses.curs_set(0)
        win.timeout(90)


def confirm_dialog(win, title: str, message: str) -> bool:
    win.timeout(-1)
    height, width = win.getmaxyx()
    top = max(1, height // 2 - 2)
    box_width = min(66, width - 4)
    left = max(2, (width - box_width) // 2)
    theme = setup_theme()

    try:
        for r in range(5):
            put(win, top + r, left, " " * box_width, theme.danger)
        put(win, top, left, "╭" + "─" * (box_width - 2) + "╮", theme.danger)
        put(win, top + 1, left, "│" + fit(f" ⚠️  {title} ", box_width - 2, "center") + "│", theme.danger)
        put(win, top + 2, left, "│" + fit(f" {message} ", box_width - 2, "center") + "│", theme.danger)
        put(win, top + 3, left, "│" + fit(" [Y] 확인   [N/Esc] 취소 ", box_width - 2, "center") + "│", theme.danger)
        put(win, top + 4, left, "╰" + "─" * (box_width - 2) + "╯", theme.danger)
        win.refresh()

        key = win.get_wch()
        return key in ("y", "Y")
    finally:
        win.timeout(90)


def file_viewer(win, path: Path) -> None:
    curses.curs_set(0)
    win.timeout(-1)
    lines: list[str] = []
    try:
        with open(path, "r", encoding="utf-8", errors="replace") as f:
            for _ in range(5000):
                line = f.readline()
                if not line:
                    break
                lines.append(line.rstrip("\r\n"))
    except Exception as e:
        lines = [f"파일을 읽을 수 없습니다: {e}"]

    scroll = 0
    theme = setup_theme()

    try:
        while True:
            height, width = win.getmaxyx()
            win.erase()
            header_text = f" 📄 {path.name} ({len(lines)} 줄) "
            put(win, 0, 0, fit(header_text, width), theme.selected)

            view_height = height - 2
            for r in range(view_height):
                line_idx = scroll + r
                if line_idx < len(lines):
                    num_str = f"{line_idx + 1:5d} │ "
                    content = lines[line_idx].expandtabs(4)
                    put(win, 1 + r, 0, num_str, curses.A_DIM)
                    put(win, 1 + r, len(num_str), clip(content, width - len(num_str) - 1))

            pct = int((scroll + view_height) / max(1, len(lines)) * 100) if lines else 100
            pct = min(100, max(0, pct))
            footer_text = f" ↑/↓·PgUp/PgDn 스크롤  ·  q/Esc 닫기  ·  {pct}% "
            put(win, height - 1, 0, fit(footer_text, width, "center"), theme.selected)
            win.refresh()

            try:
                key = win.get_wch()
            except curses.error:
                continue

            if key in ("q", "Q", "\x1b", 27):
                break
            if key in (curses.KEY_UP, "k", "K"):
                scroll = max(0, scroll - 1)
            elif key in (curses.KEY_DOWN, "j", "J"):
                scroll = min(max(0, len(lines) - view_height), scroll + 1)
            elif key in (curses.KEY_PPAGE, "u", "U"):
                scroll = max(0, scroll - view_height)
            elif key in (curses.KEY_NPAGE, "d", "D", " "):
                scroll = min(max(0, len(lines) - view_height), scroll + view_height)
            elif key in (curses.KEY_HOME, "g"):
                scroll = 0
            elif key in (curses.KEY_END, "G"):
                scroll = max(0, len(lines) - view_height)
    finally:
        win.timeout(90)


def show_info(win, entry: FileEntry, current_dir: Path) -> None:
    win.timeout(-1)
    theme = setup_theme()
    height, width = win.getmaxyx()
    top = max(1, height // 2 - 7)
    box_width = min(70, width - 4)
    left = max(2, (width - box_width) // 2)

    try:
        usage = shutil.disk_usage(current_dir)
        free_str = format_size(usage.free)
        total_str = format_size(usage.total)
    except Exception:
        free_str, total_str = "?", "?"

    try:
        owner = pwd.getpwuid(os.stat(entry.path).st_uid).pw_name
        group = grp.getgrgid(os.stat(entry.path).st_gid).gr_name
    except Exception:
        owner, group = "?", "?"

    mtime_str = datetime.fromtimestamp(entry.mtime).strftime("%Y-%m-%d %H:%M:%S") if entry.mtime else "?"

    info_lines = [
        f"이름       : {entry.name}",
        f"유형       : {'디렉터리 (Directory)' if entry.is_dir else '심볼릭 링크' if entry.is_symlink else '일반 파일'}",
        f"크기       : {format_size(entry.size)} ({entry.size:,} bytes)",
        f"수정 시각  : {mtime_str} ({relative_time(entry.mtime)})",
        f"권한/소유  : {oct(entry.mode)[-4:]} ({owner}:{group})",
        f"절대 경로  : {entry.path.resolve()}",
        f"디스크 공간: 여유 {free_str} / 전체 {total_str}",
    ]

    try:
        for r in range(len(info_lines) + 4):
            put(win, top + r, left, " " * box_width, theme.selected)
        put(win, top, left, "╭" + "─" * (box_width - 2) + "╮", theme.header)
        put(win, top + 1, left, "│" + fit(" ℹ️  HDIR 상세 파일 정보 ", box_width - 2, "center") + "│", theme.header)
        for i, line in enumerate(info_lines):
            put(win, top + 2 + i, left, "│ " + fit(line, box_width - 4) + " │", theme.header)
        put(win, top + len(info_lines) + 2, left, "│" + fit(" 아무 키나 누르면 닫힙니다 ", box_width - 2, "center") + "│", theme.header)
        put(win, top + len(info_lines) + 3, left, "╰" + "─" * (box_width - 2) + "╯", theme.header)
        win.refresh()
        win.get_wch()
    finally:
        win.timeout(90)


def show_help(win) -> None:
    win.timeout(-1)
    theme = setup_theme()
    height, width = win.getmaxyx()
    top = max(1, height // 2 - 10)
    box_width = min(74, width - 4)
    left = max(2, (width - box_width) // 2)

    help_lines = [
        "🧭 HDIR (H 파일 매니저) v0.1 - 현대적 TUI 가이드",
        "─" * (box_width - 4),
        "↑ / ↓ , j / k      : 커서 이동",
        "Enter , l          : 폴더 진입 / vim 편집기로 열기",
        "h , ~              : 홈 디렉터리 (~/)로 이동",
        "Backspace , ←      : 상위 디렉터리 (..)",
        "Space , Ins        : 파일 다중 선택 (마킹)",
        "/                  : 실시간 스마트 검색 & 필터",
        ".                  : 숨김 파일(Dotfiles) 표시 토글",
        "p                  : 👁️ 실시간 라이브 미리보기 패널 토글",
        "a                  : 🤖 AI 도구 실행기 (Claude/Codex/AGY...)",
        "F1 / ?             : 도움말",
        "F2 / i             : 파일 및 디스크 상세 정보",
        "F3 / v             : 전체화면 텍스트 뷰어",
        "F4 / e             : 기본 에디터($EDITOR)로 열기",
        "F5 / c             : 파일 복사 (Copy)",
        "F6 / r             : 이동 및 이름 변경 (Move/Rename)",
        "F7 / n             : 새 폴더 생성 (Mkdir)",
        "F8 / x / Del       : 안전 파일 삭제 (Delete)",
        "F9 / s             : 정렬 기준 변경 (이름/크기/시간/확장자)",
        "t                  : 🪟 tmux 워크스페이스 매니저 전환",
        "F10 / q / Esc      : 종료",
    ]

    try:
        for r in range(len(help_lines) + 2):
            put(win, top + r, left, " " * box_width, theme.selected)
        put(win, top, left, "╭" + "─" * (box_width - 2) + "╮", theme.header)
        for i, line in enumerate(help_lines):
            style = theme.header | curses.A_BOLD if i in (0, 1) else theme.header
            put(win, top + 1 + i, left, "│ " + fit(line, box_width - 4) + " │", style)
        put(win, top + len(help_lines) + 1, left, "╰" + "─" * (box_width - 2) + "╯", theme.header)
        win.refresh()
        win.get_wch()
    finally:
        win.timeout(90)


def ai_launcher_menu(win, current_dir: Path) -> None:
    """Modern spotlight AI tools launcher modal."""
    win.timeout(-1)  # Ensure modal blocks and waits for keypress
    theme = setup_theme()
    selected_idx = 0

    try:
        while True:
            tools = load_ai_tools()
            entries = list(tools)
            entries.append({"name": "✨ + 새 AI 도구 추가...", "command": "", "icon": "➕", "desc": "새로운 AI CLI 도구를 리스트에 추가합니다"})

            height, width = win.getmaxyx()
            box_width = min(74, width - 4)
            box_height = min(height - 4, len(entries) + 6)
            top = max(1, (height - box_height) // 2)
            left = max(2, (width - box_width) // 2)

            selected_idx = min(selected_idx, max(0, len(entries) - 1))

            # Render dialog frame
            for r in range(box_height):
                put(win, top + r, left, " " * box_width, theme.selected)
            put(win, top, left, "╭" + "─" * (box_width - 2) + "╮", theme.header)
            put(win, top + 1, left, "│" + fit(" 🤖 AI Workspace Assistant ", box_width - 2, "center") + "│", theme.header)
            put(win, top + 2, left, "├" + "─" * (box_width - 2) + "┤", theme.header)

            for i, item in enumerate(entries):
                row = top + 3 + i
                is_cursor = (i == selected_idx)
                is_add = (i == len(entries) - 1)

                cursor_mark = "▶" if is_cursor else " "
                if is_add:
                    text = f"{cursor_mark} {item['icon']} {item['name']}"
                else:
                    num = f"{i + 1}."
                    text = f"{cursor_mark} {num:>2} {item.get('icon', '⚡')} {fit(item['name'], 20)} │ {clip(item['command'], box_width - 36)}"

                style = theme.selected if is_cursor else theme.header
                put(win, row, left, "│ " + fit(text, box_width - 4) + " │", style)

            put(win, top + box_height - 2, left, "├" + "─" * (box_width - 2) + "┤", theme.header)
            footer_hint = " Enter 실행 · e 수정 · +/n 추가 · d/x 삭제 · Esc 닫기 "
            put(win, top + box_height - 1, left, "│" + fit(footer_hint, box_width - 2, "center") + "│", theme.header)
            put(win, top + box_height, left, "╰" + "─" * (box_width - 2) + "╯", theme.header)
            win.refresh()

            try:
                key = win.get_wch()
            except curses.error:
                continue

            if key in ("\x1b", 27, "q", "Q"):
                break

            # Cursor navigation: Up / Down / Tab / Home / End
            if key in (curses.KEY_UP, "k", "K", curses.KEY_BTAB):
                selected_idx = (selected_idx - 1) % len(entries)
            elif key in (curses.KEY_DOWN, "j", "J", "\t"):
                selected_idx = (selected_idx + 1) % len(entries)
            elif key in (curses.KEY_HOME, "g"):
                selected_idx = 0
            elif key in (curses.KEY_END, "G"):
                selected_idx = len(entries) - 1

            # Quick number selection (1..9)
            elif isinstance(key, str) and key in "123456789":
                num_idx = int(key) - 1
                if num_idx < len(tools):
                    tool = tools[num_idx]
                    run_interactive_command(tool["command"], current_dir)
                    break

            # Edit selected tool (e / E / F2)
            elif key in ("e", "E", curses.KEY_F2):
                if selected_idx < len(tools):
                    target_tool = tools[selected_idx]
                    new_name = prompt_text(win, "AI 도구 이름 수정", "도구 이름", target_tool["name"])
                    if new_name is not None and new_name.strip():
                        new_cmd = prompt_text(win, "실행 명령어 수정", "명령어", target_tool["command"])
                        if new_cmd is not None and new_cmd.strip():
                            target_tool["name"] = new_name.strip()
                            target_tool["command"] = new_cmd.strip()
                            target_tool["desc"] = new_name.strip()
                            save_ai_tools(tools)

            # Add new tool (+ / n / N / Ins)
            elif key in ("+", "n", "N", curses.KEY_IC):
                name = prompt_text(win, "새 AI 도구 등록", "도구 이름", "")
                if name is not None and name.strip():
                    cmd = prompt_text(win, "실행 명령어", "명령어", "")
                    if cmd is not None and cmd.strip():
                        new_item = {"name": name.strip(), "command": cmd.strip(), "icon": "🤖", "desc": name.strip()}
                        tools.append(new_item)
                        save_ai_tools(tools)
                        selected_idx = len(tools) - 1

            # Delete selected tool (d / D / x / X / Del)
            elif key in ("d", "D", "x", "X", curses.KEY_DC):
                if selected_idx < len(tools):
                    item_to_delete = tools[selected_idx]
                    if confirm_dialog(win, "도구 삭제", f"‘{item_to_delete['name']}’ 도구를 삭제할까요?"):
                        tools.pop(selected_idx)
                        save_ai_tools(tools)
                        selected_idx = max(0, min(selected_idx, len(tools) - 1))

            # Enter / Execute or Add
            elif key in ("\n", "\r", curses.KEY_ENTER):
                if selected_idx == len(entries) - 1:
                    name = prompt_text(win, "새 AI 도구 등록", "도구 이름", "")
                    if name is not None and name.strip():
                        cmd = prompt_text(win, "실행 명령어", "명령어", "")
                        if cmd is not None and cmd.strip():
                            new_item = {"name": name.strip(), "command": cmd.strip(), "icon": "🤖", "desc": name.strip()}
                            tools.append(new_item)
                            save_ai_tools(tools)
                            selected_idx = len(tools) - 1
                else:
                    tool = tools[selected_idx]
                    run_interactive_command(tool["command"], current_dir)
                    break
    finally:
        win.timeout(90)


def render_preview_pane(win, top: int, left: int, height: int, width: int, entry: FileEntry | None, theme: ThemeColors) -> None:
    """Render live preview of the currently selected file or directory."""
    if width < 12 or height < 3:
        return

    inner_h = height - 2
    inner_w = width - 4

    if not entry:
        put(win, top, left, "╭" + "─" * (width - 2) + "╮", theme.border)
        for r in range(1, height - 1):
            put(win, top + r, left, "│" + " " * (width - 2) + "│", theme.border)
        put(win, top + height - 1, left, "╰" + "─" * (width - 2) + "╯", theme.border)
        put(win, top + 1, left + 2, fit("선택된 파일 없음", inner_w), curses.A_DIM)
        return

    icon, col = entry_icon_and_color(entry, theme)
    title_str = clip(f" {icon}{entry.name} ", width - 6)
    dashes = max(0, width - 4 - cell_width(title_str))
    top_line = "╭─" + title_str + ("─" * dashes) + "╮"

    # Draw full box outline with clean spaces inside
    put(win, top, left, fit(top_line, width), theme.border)
    put(win, top, left + 2, title_str, theme.header)

    for r in range(1, height - 1):
        put(win, top + r, left, "│" + (" " * (width - 2)) + "│", theme.border)
    put(win, top + height - 1, left, "╰" + "─" * (width - 2) + "╯", theme.border)

    if entry.is_dir:
        try:
            items = list(os.scandir(entry.path))
            dirs = sum(1 for i in items if i.is_dir())
            files = len(items) - dirs
            put(win, top + 1, left + 2, fit(f"📁 하위 디렉터리: {dirs}개", inner_w), theme.dir_color)
            put(win, top + 2, left + 2, fit(f"📄 일반 파일     : {files}개", inner_w), theme.doc_color)
            put(win, top + 3, left + 2, fit("─" * inner_w, inner_w), theme.border)

            for idx, item in enumerate(items[:inner_h - 4]):
                item_icon = "📁 " if item.is_dir() else "📄 "
                put(win, top + 4 + idx, left + 2, fit(f"{item_icon}{item.name}", inner_w), curses.A_DIM)
        except Exception as e:
            put(win, top + 1, left + 2, fit(f"디렉터리 정보: {e}", inner_w), curses.A_DIM)
    elif entry.ext in {
        ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".tiff", ".tif", ".svg",
        ".zip", ".tar", ".gz", ".7z", ".rar", ".deb", ".rpm", ".iso", ".dmg",
        ".pdf", ".exe", ".bin", ".so", ".dylib", ".dll", ".o", ".a", ".wasm",
        ".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac",
        ".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v"
    }:
        try:
            mtime_str = datetime.fromtimestamp(entry.mtime).strftime("%Y-%m-%d %H:%M") if entry.mtime else "?"
            ext_label = entry.ext[1:].upper() + " 파일" if entry.ext else "바이너리 파일"
            put(win, top + 1, left + 2, fit(f"📦 유형 : {ext_label}", inner_w), theme.media_color)
            put(win, top + 2, left + 2, fit(f"📏 크기 : {format_size(entry.size)} ({entry.size:,} B)", inner_w), theme.doc_color)
            put(win, top + 3, left + 2, fit(f"⏱️ 수정 : {mtime_str}", inner_w), curses.A_DIM)
            put(win, top + 4, left + 2, fit("─" * inner_w, inner_w), theme.border)
            put(win, top + 5, left + 2, fit("💡 바이너리/미디어 파일입니다.", inner_w), curses.A_DIM)
            put(win, top + 6, left + 2, fit("   Enter 키로 실행 또는 정보 확인", inner_w), curses.A_DIM)
        except Exception as e:
            put(win, top + 1, left + 2, fit(f"파일 정보: {e}", inner_w), curses.A_DIM)
    else:
        try:
            with open(entry.path, "r", encoding="utf-8") as f:
                for r in range(inner_h):
                    line = f.readline()
                    if not line:
                        break
                    line_num = f"{r + 1:2d} "
                    avail_content_w = max(0, inner_w - len(line_num))
                    line_txt = line.rstrip("\r\n").expandtabs(2)
                    put(win, top + 1 + r, left + 2, line_num, curses.A_DIM)
                    put(win, top + 1 + r, left + 2 + len(line_num), fit(line_txt, avail_content_w))
        except Exception:
            put(win, top + 1, left + 2, fit("📦 바이너리 파일", inner_w), theme.media_color)
            put(win, top + 2, left + 2, fit(f"📏 크기 : {format_size(entry.size)}", inner_w), theme.doc_color)


def hdir_main(win) -> str | None:
    curses.curs_set(0)
    win.keypad(True)
    win.timeout(90)  # ~11 FPS smooth non-blocking animation timer
    theme = setup_theme()

    current_dir = Path.cwd().resolve()
    cursor_idx = 0
    scroll_offset = 0
    show_hidden = False
    show_preview = True
    sort_key = "name"
    sort_rev = False
    marked_paths: set[Path] = set()
    message = ""
    filter_query = ""
    frame_tick = 0

    while True:
        frame_tick += 1
        all_entries = read_directory(current_dir, show_hidden, sort_key, sort_rev)
        entries: list[FileEntry] = []
        if current_dir.parent != current_dir:
            parent_entry = FileEntry(
                name="..",
                path=current_dir.parent,
                is_dir=True,
                is_symlink=False,
                size=0,
                mtime=0.0,
                mode=0,
                ext="",
                is_exec=False,
            )
            entries.append(parent_entry)

        if filter_query:
            filtered = [e for e in all_entries if filter_query.lower() in e.name.lower()]
            entries.extend(filtered)
        else:
            entries.extend(all_entries)

        if not entries:
            cursor_idx = 0
        else:
            cursor_idx = max(0, min(cursor_idx, len(entries) - 1))

        height, width = win.getmaxyx()
        win.erase()

        if height < 12 or width < 48:
            put(win, 0, 0, f"터미널 화면이 너무 작습니다 ({width}×{height}). 최소 48×12", theme.warning)
            win.refresh()
            try:
                k = win.get_wch()
                if k in ("q", "Q", "\x1b", 27):
                    return str(current_dir)
            except curses.error:
                pass
            continue

        # 1. Top Header Bar
        try:
            usage = shutil.disk_usage(current_dir)
            free_str = format_size(usage.free)
        except Exception:
            free_str = "?"

        # Top breadcrumb path
        home_dir = str(Path.home())
        raw_path = str(current_dir)
        display_path = raw_path.replace(home_dir, "~") if raw_path.startswith(home_dir) else raw_path

        top_left = f" 🧭 {display_path} "
        top_right = f" 💾 {free_str} 여유 "
        header_text = fit(top_left, width - cell_width(top_right)) + top_right
        put(win, 0, 0, fit(header_text, width), theme.selected)

        # 2. Main Area Layout Calculation (Split Pane)
        main_top = 1
        main_bottom = height - 2
        main_height = max(4, main_bottom - main_top)

        is_wide = (width >= 56) and show_preview
        if is_wide:
            file_list_w = max(30, int(width * 0.55))
            preview_left = file_list_w + 1
            preview_w = width - preview_left
        else:
            file_list_w = width
            preview_w = 0

        # Column Header for File List
        col_time_w = 10
        col_size_w = 9
        col_name_w = max(10, file_list_w - 27)
        col_header = "  " + fit("이름 (Name)", col_name_w) + " │ " + fit("크기", col_size_w, "right") + " │ " + fit("수정", col_time_w)
        put(win, main_top, 0, fit(col_header, file_list_w), curses.A_REVERSE | curses.A_BOLD)
        if is_wide:
            put(win, main_top, file_list_w, " ")

        list_height = max(1, main_height - 1)
        if cursor_idx < scroll_offset:
            scroll_offset = cursor_idx
        elif cursor_idx >= scroll_offset + list_height:
            scroll_offset = cursor_idx - list_height + 1
        scroll_offset = max(0, min(scroll_offset, max(0, len(entries) - list_height)))

        visible_entries = entries[scroll_offset:scroll_offset + list_height]
        for r, entry in enumerate(visible_entries):
            idx = scroll_offset + r
            is_cursor = (idx == cursor_idx)
            is_marked = (entry.path in marked_paths)

            icon, entry_color_style = entry_icon_and_color(entry, theme)
            size_str = "<DIR>" if entry.is_dir else format_size(entry.size)
            time_str = relative_time(entry.mtime) if entry.name != ".." else ""

            mark_str = "> " if is_cursor else ("* " if is_marked else "  ")
            display_name = f"{icon}{entry.name}"

            row_text = mark_str + fit(display_name, col_name_w) + " │ " + fit(size_str, col_size_w, "right") + " │ " + fit(time_str, col_time_w)

            if is_cursor:
                style = theme.selected
            elif is_marked:
                style = theme.marked
            else:
                style = entry_color_style

            put(win, main_top + 1 + r, 0, fit(row_text, file_list_w), style)
            if is_wide:
                put(win, main_top + 1 + r, file_list_w, " ")

        # 4. Live Preview Pane (Right side)
        current_entry = entries[cursor_idx] if entries else None
        if is_wide:
            render_preview_pane(win, main_top, preview_left, main_height, preview_w, current_entry, theme)

        # 5. Status Bar
        marked_count = len(marked_paths)
        marked_size = sum(get_entry(p).size for p in marked_paths if p.exists() and not p.is_dir())
        status_left = f" 📁 항목 {len(all_entries)}개"
        if filter_query:
            status_left += f" [🔍 {filter_query}]"
        if marked_count > 0:
            status_left += f" │ 선택: {marked_count}개 ({format_size(marked_size)})"
        status_left += " │ a:AI도구 │ t:tmux │ p:미리보기"
        if message:
            status_left = f" {message}"
        sort_names = {"name": "이름", "size": "크기", "mtime": "시간", "ext": "확장자"}
        status_right = f"정렬: {sort_names.get(sort_key, '이름')}{'▲' if sort_rev else '▼'} │ 숨김: {'ON' if show_hidden else 'OFF'} "
        status_line = fit(status_left, width - cell_width(status_right)) + status_right
        put(win, height - 2, 0, fit(status_line, width), theme.selected)

        # 6. Bottom Function Keys
        fkeys = [
            ("1", "도움"),
            ("2", "정보"),
            ("3", "보기"),
            ("4", "편집"),
            ("5", "복사"),
            ("6", "이동"),
            ("7", "새폴더"),
            ("8", "삭제"),
            ("9", "정렬"),
            ("10", "종료"),
        ]
        fbar_col = 0
        slot_w = max(4, width // 10)
        for num, label in fkeys:
            num_str = f"{num}"
            put(win, height - 1, fbar_col, num_str, theme.pill_num)
            put(win, height - 1, fbar_col + len(num_str), fit(label, slot_w - len(num_str)), theme.status_bar)
            fbar_col += slot_w

        win.refresh()

        try:
            key = win.get_wch()
        except curses.error:
            # Animation timeout tick
            continue

        message = ""

        # Secret F12 exit shortcut (not displayed in UI as requested)
        if key in (curses.KEY_F12, 276, "\x1b[24~"):
            return str(current_dir)

        if key in ("\x1b", 27, "q", "Q"):
            return str(current_dir)

        if key in (curses.KEY_UP, "k", "K"):
            cursor_idx = max(0, cursor_idx - 1)
        elif key in (curses.KEY_DOWN, "j", "J"):
            cursor_idx = min(max(0, len(entries) - 1), cursor_idx + 1)
        elif key in (curses.KEY_PPAGE, "u", "U"):
            cursor_idx = max(0, cursor_idx - list_height)
        elif key in (curses.KEY_NPAGE, "d", "D"):
            cursor_idx = min(max(0, len(entries) - 1), cursor_idx + list_height)
        elif key in (curses.KEY_HOME, "g"):
            cursor_idx = 0
        elif key in (curses.KEY_END, "G"):
            cursor_idx = max(0, len(entries) - 1)

        # 'a' key: Open AI Tools Launcher
        elif key in ("a", "A", 97, 65):
            ai_launcher_menu(win, current_dir)

        # 'p' key: Toggle Live Preview Pane
        elif key in ("p", "P", 112, 80):
            show_preview = not show_preview
            if show_preview and width < 56:
                message = f"⚠️ 터미널 폭이 좁습니다 (미리보기 최소 56칸 필요, 현재 {width}칸)"
            else:
                message = f"라이브 미리보기: {'표시 (ON)' if show_preview else '숨김 (OFF)'}"

        elif key in ("\n", "\r", curses.KEY_ENTER, "l", curses.KEY_RIGHT):
            if entries:
                selected_entry = entries[cursor_idx]
                if selected_entry.is_dir:
                    try:
                        new_path = selected_entry.path.resolve()
                        if new_path.is_dir():
                            current_dir = new_path
                            cursor_idx = 0
                            scroll_offset = 0
                            filter_query = ""
                    except Exception as e:
                        message = f"❌ 이동 실패: {e}"
                else:
                    if selected_entry.ext.lower() in {
                        ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".tiff", ".tif", ".svg",
                        ".zip", ".tar", ".gz", ".7z", ".rar", ".deb", ".rpm", ".iso", ".dmg",
                        ".pdf", ".exe", ".bin", ".so", ".dylib", ".dll", ".o", ".a", ".wasm",
                        ".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac",
                        ".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v"
                    }:
                        message = f"ℹ️ 이미지/미디어 파일은 vi로 편집할 수 없습니다 ({selected_entry.name})"
                    else:
                        editor = os.environ.get("EDITOR", "vim" if shutil.which("vim") else "vi")
                        target_file = str(selected_entry.path)
                        run_interactive_command(f"{editor} {target_file}", current_dir)

        # 'h' / '~' key: Navigate to Home directory (~/)
        elif key in ("h", "H", 104, 72, "~"):
            home_path = Path.home().resolve()
            if current_dir != home_path:
                current_dir = home_path
                cursor_idx = 0
                scroll_offset = 0
                filter_query = ""
                message = "🏠 홈 디렉터리로 이동 (~)"

        # Backspace / Left arrow: Go to parent directory (..)
        elif key in ("\b", "\x7f", curses.KEY_BACKSPACE, curses.KEY_LEFT):
            if current_dir.parent != current_dir:
                old_name = current_dir.name
                current_dir = current_dir.parent
                all_prev = read_directory(current_dir, show_hidden, sort_key, sort_rev)
                cursor_idx = next((i + 1 for i, e in enumerate(all_prev) if e.name == old_name), 0)
                filter_query = ""

        elif key in (" ", curses.KEY_IC):
            if entries:
                target = entries[cursor_idx]
                if target.name != "..":
                    if target.path in marked_paths:
                        marked_paths.remove(target.path)
                    else:
                        marked_paths.add(target.path)
                    cursor_idx = min(len(entries) - 1, cursor_idx + 1)

        elif key == ".":
            show_hidden = not show_hidden
            message = f"숨김 파일: {'표시 (ON)' if show_hidden else '숨김 (OFF)'}"

        elif key == "/":
            q = prompt_text(win, "파일 검색", "검색어", filter_query)
            if q is not None:
                filter_query = q
                cursor_idx = 0

        elif key == "t":
            t_path = Path("/home/justin/works/agit/scripts/tmux-session-picker.py")
            if t_path.exists():
                run_interactive_command(f"python3 {t_path}", current_dir)

        elif key in (curses.KEY_F1, "?", "F1"):
            show_help(win)

        elif key in (curses.KEY_F2, "i", "F2"):
            if entries:
                show_info(win, entries[cursor_idx], current_dir)

        elif key in (curses.KEY_F3, "v", "F3"):
            if entries and not entries[cursor_idx].is_dir:
                file_viewer(win, entries[cursor_idx].path)

        elif key in (curses.KEY_F4, "e", "F4"):
            if entries and not entries[cursor_idx].is_dir:
                selected = entries[cursor_idx]
                if selected.ext.lower() in {
                    ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".ico", ".tiff", ".tif", ".svg",
                    ".zip", ".tar", ".gz", ".7z", ".rar", ".deb", ".rpm", ".iso", ".dmg",
                    ".pdf", ".exe", ".bin", ".so", ".dylib", ".dll", ".o", ".a", ".wasm",
                    ".mp3", ".wav", ".flac", ".m4a", ".ogg", ".aac",
                    ".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v"
                }:
                    message = f"ℹ️ 이미지/미디어 파일은 vi로 편집할 수 없습니다 ({selected.name})"
                else:
                    editor = os.environ.get("EDITOR", "vim" if shutil.which("vim") else "vi")
                    target_file = str(selected.path)
                    run_interactive_command(f"{editor} {target_file}", current_dir)

        elif key in (curses.KEY_F5, "c", "F5"):
            targets = list(marked_paths) if marked_paths else ([entries[cursor_idx].path] if entries and entries[cursor_idx].name != ".." else [])
            if targets:
                dest = prompt_text(win, "파일 복사", "복사할 대상 경로", str(current_dir))
                if dest:
                    dest_path = Path(dest).expanduser().resolve()
                    count = 0
                    for t in targets:
                        try:
                            if t.is_dir():
                                shutil.copytree(t, dest_path / t.name, dirs_exist_ok=True)
                            else:
                                shutil.copy2(t, dest_path / t.name if dest_path.is_dir() else dest_path)
                            count += 1
                        except Exception as e:
                            message = f"❌ 복사 실패: {e}"
                            break
                    if count > 0:
                        message = f"✅ {count}개 항목을 복사했습니다."
                        marked_paths.clear()

        elif key in (curses.KEY_F6, "r", "F6"):
            targets = list(marked_paths) if marked_paths else ([entries[cursor_idx].path] if entries and entries[cursor_idx].name != ".." else [])
            if targets:
                if len(targets) == 1:
                    new_name = prompt_text(win, "이름 변경 / 이동", "새 경로 또는 이름", targets[0].name)
                    if new_name:
                        try:
                            target_dest = (current_dir / new_name) if "/" not in new_name else Path(new_name).expanduser().resolve()
                            shutil.move(targets[0], target_dest)
                            message = f"✅ 이름을 변경했습니다: {new_name}"
                            marked_paths.clear()
                        except Exception as e:
                            message = f"❌ 이동 실패: {e}"
                else:
                    dest = prompt_text(win, "선택 파일 일괄 이동", "대상 디렉터리", str(current_dir))
                    if dest:
                        dest_path = Path(dest).expanduser().resolve()
                        count = 0
                        for t in targets:
                            try:
                                shutil.move(t, dest_path / t.name)
                                count += 1
                            except Exception as e:
                                message = f"❌ 이동 실패: {e}"
                                break
                        if count > 0:
                            message = f"✅ {count}개 항목을 이동했습니다."
                            marked_paths.clear()

        elif key in (curses.KEY_F7, "n", "F7"):
            folder_name = prompt_text(win, "새 폴더 만들기", "폴더 이름", "")
            if folder_name:
                try:
                    (current_dir / folder_name).mkdir(parents=True, exist_ok=False)
                    message = f"✅ 폴더를 생성했습니다: {folder_name}"
                except Exception as e:
                    message = f"❌ 폴더 생성 실패: {e}"

        elif key in (curses.KEY_F8, "x", curses.KEY_DC, "F8"):
            targets = list(marked_paths) if marked_paths else ([entries[cursor_idx].path] if entries and entries[cursor_idx].name != ".." else [])
            if targets:
                names_str = f"{len(targets)}개 항목" if len(targets) > 1 else f"‘{targets[0].name}’"
                if confirm_dialog(win, "파일 삭제", f"{names_str}을(를) 정말 삭제할까요?"):
                    count = 0
                    for t in targets:
                        try:
                            if t.is_dir() and not t.is_symlink():
                                shutil.rmtree(t)
                            else:
                                t.unlink()
                            count += 1
                        except Exception as e:
                            message = f"❌ 삭제 실패: {e}"
                            break
                    if count > 0:
                        message = f"🗑️ {count}개 항목을 삭제했습니다."
                        marked_paths.clear()

        elif key in (curses.KEY_F9, "s", "F9"):
            sort_cycle = ["name", "size", "mtime", "ext"]
            if sort_key in sort_cycle:
                idx = (sort_cycle.index(sort_key) + 1) % len(sort_cycle)
                sort_key = sort_cycle[idx]
            else:
                sort_key = "name"
            message = f"정렬: {sort_names.get(sort_key)}"

        elif key in (curses.KEY_F10, "F10"):
            return str(current_dir)


def main() -> int:
    if not sys.stdin.isatty() or not sys.stdout.isatty():
        print("h: 대화형 터미널에서 실행해 주세요.", file=sys.stderr)
        return 1

    cwd_file = os.environ.get("H_CWD_FILE")
    for arg in sys.argv[1:]:
        if arg.startswith("--cwd-file="):
            cwd_file = arg.split("=", 1)[1]
        elif arg == "--cwd-file" and len(sys.argv) > sys.argv.index(arg) + 1:
            cwd_file = sys.argv[sys.argv.index(arg) + 1]

    last_dir = curses.wrapper(hdir_main)

    if last_dir and os.path.isdir(last_dir):
        # Global fallback file
        try:
            Path("/tmp/.h_last_dir").write_text(last_dir, encoding="utf-8")
        except Exception:
            pass
        # Session / process specific cwd file
        if cwd_file:
            try:
                Path(cwd_file).write_text(last_dir, encoding="utf-8")
            except Exception:
                pass

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
