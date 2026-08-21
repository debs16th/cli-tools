#!/usr/bin/env python3
"""Compact keyboard-first tmux workspace manager installed as `t`."""
from __future__ import annotations

import curses
import os
import shutil
import subprocess
import sys
import time
import unicodedata
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path

SEP = "\t"
MIN_WIDTH = 28
MIN_HEIGHT = 8


@dataclass(frozen=True)
class Item:
    kind: str
    key: str
    name: str
    active: bool
    fields: tuple[str, ...]


@dataclass(frozen=True)
class Colors:
    accent: int
    selected: int
    active: int
    warning: int
    danger: int
    special: int


def tmux(*args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(["tmux", *args], capture_output=True, text=True, check=False)


def error(result: subprocess.CompletedProcess[str]) -> str:
    text = (result.stderr or result.stdout or "tmux 명령에 실패했습니다.").strip().splitlines()
    return text[-1] if text else "tmux 명령에 실패했습니다."


def query(command: list[str], formats: list[str]) -> list[list[str]]:
    result = tmux(*command, "-F", SEP.join(formats))
    if result.returncode:
        if "no server running" in error(result).lower():
            return []
        raise RuntimeError(error(result))
    parsed = [line.split(SEP) for line in result.stdout.splitlines() if line]
    malformed = next((values for values in parsed if len(values) != len(formats)), None)
    if malformed is not None:
        raise RuntimeError("tmux 목록 형식을 해석하지 못했습니다. 화면을 새로고침해 주세요.")
    return parsed


def load_items(view: str, session: str | None, window: str | None) -> list[Item]:
    if view == "sessions":
        values = query(["list-sessions"], ["#{session_name}", "#{session_windows}", "#{session_attached}", "#{session_created}", "#{session_activity}", "#{session_path}"])
        return [Item(view, v[0], v[0], int(v[2]) > 0, tuple(v[1:])) for v in values]
    if view == "windows":
        values = query(["list-windows", "-t", session or ""], ["#{window_index}", "#{window_name}", "#{window_panes}", "#{window_active}", "#{pane_current_command}", "#{pane_current_path}"])
        return [Item(view, v[0], v[1], v[3] == "1", (v[2], *v[4:])) for v in values]
    if view == "panes":
        values = query(["list-panes", "-t", f"{session}:{window}"], ["#{pane_id}", "#{pane_index}", "#{pane_title}", "#{pane_active}", "#{window_zoomed_flag}", "#{pane_width}", "#{pane_height}", "#{pane_current_command}", "#{pane_current_path}", "#{pane_pid}"])
        return [Item(view, v[0], v[2] or v[7], v[3] == "1", (v[1], *v[4:])) for v in values]
    values = query(["list-clients"], ["#{client_name}", "#{session_name}", "#{client_width}", "#{client_height}", "#{client_created}", "#{client_activity}", "#{client_tty}"])
    return [Item(view, v[0], v[0], True, tuple(v[1:])) for v in values]


def cell_width(text: str) -> int:
    return sum(0 if unicodedata.combining(c) or unicodedata.category(c) in ("Mn", "Me") else 2 if unicodedata.east_asian_width(c) in ("W", "F") else 1 for c in text)


def clip(text: str, width: int) -> str:
    output, used = "", 0
    for char in text:
        size = cell_width(char)
        if used + size > width:
            break
        output, used = output + char, used + size
    return output


def fit(text: str, width: int) -> str:
    value = clip(text, width)
    return value + " " * max(0, width - cell_width(value))


def put(win, row: int, col: int, text: str, style: int = 0) -> None:
    height, width = win.getmaxyx()
    if not (0 <= row < height and 0 <= col < width - 1):
        return
    try:
        win.addstr(row, col, clip(text, width - col - 1), style)
    except curses.error:
        pass


def palette() -> Colors:
    fallback = Colors(curses.A_BOLD, curses.A_REVERSE, curses.A_BOLD, curses.A_BOLD, curses.A_BOLD, curses.A_BOLD)
    if not curses.has_colors():
        return fallback
    try:
        curses.start_color()
        curses.use_default_colors()
        if curses.COLORS >= 256:
            curses.init_pair(1, 117, -1)   # Accent: Ice Blue (#7dcfff)
            curses.init_pair(2, 231, 238)  # Selected: Pure White on Deep Slate (#283457)
            curses.init_pair(3, 121, -1)   # Active: Soft Mint (#73daca)
            curses.init_pair(4, 221, -1)   # Warning/Gold: Soft Amber (#e0af68)
            curses.init_pair(5, 204, -1)   # Danger: Soft Coral Red (#f7768e)
            curses.init_pair(6, 177, -1)   # Special: Lavender Violet (#bb9af7)
        else:
            for number, foreground, background in [(1, curses.COLOR_CYAN, -1), (2, curses.COLOR_WHITE, curses.COLOR_BLUE), (3, curses.COLOR_GREEN, -1), (4, curses.COLOR_YELLOW, -1), (5, curses.COLOR_RED, -1), (6, curses.COLOR_MAGENTA, -1)]:
                curses.init_pair(number, foreground, background)
        return Colors(*[curses.color_pair(i) | (curses.A_BOLD if i != 2 else 0) for i in range(1, 7)])
    except curses.error:
        return fallback


def set_cursor(visibility: int) -> None:
    """Change cursor visibility when the current terminal supports it."""
    try:
        curses.curs_set(visibility)
    except curses.error:
        pass


T_FRAMES = [
    # 00: Particle ignition at top-left, beam enters left wingtip
    [
        "  ✦   ·       ·       ✧     ·  ",
        "  ▄▓███████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████          ✦    ",
        "           █████               ",
        "         · ▀▀▀▀▀ ✧             ",
    ],
    # 01: Wave gathers speed on left wing
    [
        "    ✧   ✦       ·       ·      ",
        "  ▄█▓██████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  ✧ ",
        "           █████               ",
        "           █████               ",
        "       ✦ · ▀▀▀▀▀               ",
    ],
    # 02: Wave crest sweeping through mid-left wing
    [
        "      ·   ✧   ✦       ·        ",
        "  ▄███▓████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████             · ",
        "           █████          ✦    ",
        "         · ▀▀▀▀▀               ",
    ],
    # 03: Wave surging toward center junction
    [
        "        ·   ✧   ✦       ·      ",
        "  ▄█████▓██████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "         · █████               ",
        "           █████        ✧      ",
        "           ▀▀▀▀▀ ✦             ",
    ],
    # 04: Approaching core fusion
    [
        "          ·   ✧   ✦            ",
        "  ▄███████▓████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀▓████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████          ·    ",
        "           █████               ",
        "         ✧ ▀▀▀▀▀   ·           ",
    ],
    # 05: CORE FUSION: Wave hits center junction - T-core charges
    [
        "            ·   ✦       ✧      ",
        "  ▄█████████▓██████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█▓███▀▀▀▀▀▀▀▀▀▀▀  · ",
        "       ·   █████               ",
        "           █████        ✦      ",
        "           ▀▀▀▀▀               ",
    ],
    # 06: SPLIT: Energy sweeps to right wing & cascades down stem
    [
        "              ·   ✧   ✦        ",
        "  ▄███████████▓████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀███▓█▀▀▀▀▀▀▀▀▀▀▀    ",
        "           ▓████        ·      ",
        "           █████               ",
        "       ✦   ▀▀▀▀▀ ✧             ",
    ],
    # 07: Right wave advances, stem center charges
    [
        "                ·   ✧   ✦   ·  ",
        "  ▄█████████████▓██████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █▓███          ✧    ",
        "           █████               ",
        "           ▀▀▀▀▀   ✦           ",
    ],
    # 08: Right wave nears right wing, stem lower charges
    [
        "        ·         ·   ✧   ✦    ",
        "  ▄███████████████▓████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████        ·      ",
        "           █▓███               ",
        "         · ▀▀▀▀▀ ✧             ",
    ],
    # 09: Right wingtip surge, stem base cap charges
    [
        "    ✧       ·         ·   ✧    ",
        "  ▄█████████████████▓██████▄ ✦ ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████               ",
        "           █████        ✦      ",
        "       · ✧ ▀▓▀▀▀ ·             ",
    ],
    # 10: WING DISCHARGE + STEM GROUND BURST (dual fireworks)
    [
        "      ✦       ·         ·   ✧  ",
        "  ▄███████████████████▓████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  ✦ ",
        "     ·     █████               ",
        "           █████               ",
        "     ✦   · ▀█▓█▀ ✦   ·  ✧      ",
    ],
    # 11: Right wingtip exit flare + sparkle cloud scatter
    [
        "        ✧       ·       ·      ",
        "  ▄█████████████████████▓██▄ ✦ ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████          ·    ",
        "      ✧    █████               ",
        "    ·    ✧ ▀███▀ ·   ✦         ",
    ],
    # 12: Particle expansion & orbital drift
    [
        "  ✦       ✧       ·       ·    ",
        "  ▄███████████████████████▓▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  ✧ ",
        "           █████               ",
        "           █████        ✦      ",
        "      ✦  · ▀▀▀▀▀ ✧  ·          ",
    ],
    # 13: CLAUDE BREATHING BLOOM: Global resonant shimmer
    [
        "    · ✦       ✧       ·     ·  ",
        "  ▄▓█████████████████████▓█▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "      ✦    █████        ·      ",
        "           █████               ",
        "         ✧ ▀▀▀▀▀ ·    ✦        ",
    ],
    # 14: Cybernetic scanline sweep (horizontal matrix slice)
    [
        "        · ✦       ✧       ·    ",
        "  ▄▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "    ·      █████          ✧    ",
        "           █████    ✦          ",
        "       ·   ▀▀▀▀▀               ",
    ],
    # 15: Scanline shifts to lower bevel bar
    [
        "          · ✦       ✧       ·  ",
        "  ▄████████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀▒▒▒▒▒▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████        ·      ",
        "      ✧    █████               ",
        "           ▀▀▀▀▀ ✦             ",
    ],
    # 16: Braille quantum matrix & stem energy resonance
    [
        "    ·       · ✦       ✧        ",
        "  ▄████████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  · ",
        "   ·       ▒▒▒▒▒               ",
        "           █████        ✦      ",
        "         · ▀▀▀▀▀ ✧             ",
    ],
    # 17: Stem lower resonance
    [
        "      ✧       · ✦       ✧      ",
        "  ▄████████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████          ·    ",
        "       ✦   ▒▒▒▒▒               ",
        "           ▀▀▀▀▀   ✧           ",
    ],
    # 18: Harmonic reverse wave begins (right wing return)
    [
        "        ✦       · ✦       ✧    ",
        "  ▄███████████████████▓████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "     ·     █████               ",
        "           █████        ·      ",
        "       ✧ · ▀▀▀▀▀ ✦             ",
    ],
    # 19: Harmonic wave traveling mid-right
    [
        "          ✧       · ✦       ·  ",
        "  ▄███████████████▓████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  ✧ ",
        "           █████               ",
        "           █████          ✦    ",
        "         · ▀▀▀▀▀               ",
    ],
    # 20: Harmonic wave passing center junction
    [
        "    ·       ✧       · ✦        ",
        "  ▄███████████▓████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀███▓█▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████        ·      ",
        "      ✦    █████               ",
        "           ▀▀▀▀▀ ✧  ·          ",
    ],
    # 21: Harmonic wave traveling mid-left
    [
        "      ·       ✧       · ✦      ",
        "  ▄███████▓████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████               ",
        "           █████        ✦      ",
        "         ✧ ▀▀▀▀▀ ·             ",
    ],
    # 22: Harmonic wave returning to left wing
    [
        "        ·       ✧       · ✦    ",
        "  ▄███▓████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀  · ",
        "       ✦   █████               ",
        "           █████          ✧    ",
        "       ·   ▀▀▀▀▀               ",
    ],
    # 23: Celestial orbit convergence - seamless reset to 00
    [
        "  ·       ·       ✧       · ✦  ",
        "  ▄█▓██████████████████████▄   ",
        "  ▀▀▀▀▀▀▀▀▀█████▀▀▀▀▀▀▀▀▀▀▀    ",
        "           █████        ·      ",
        "     ✧     █████               ",
        "           ▀▀▀▀▀ ✦ ·           ",
    ],
]


def draw_t(win, frame: int, colors: Colors) -> bool:
    """Draw the refined Codex and Claude Code inspired T animation."""
    height, width = win.getmaxyx()
    if os.environ.get("T_NO_ANIMATION", "").lower() in ("1", "true", "yes") or height < 17 or width < 36:
        return False
    cycle = frame % len(T_FRAMES)
    art = T_FRAMES[cycle]
    art_width = max(cell_width(line) for line in art)
    left = max(1, (width - art_width) // 2)
    top = 1
    for row_idx, line in enumerate(art):
        col_offset = 0
        for ch in line:
            w = cell_width(ch)
            if ch == " ":
                col_offset += 1
                continue
            if ch == "✦":
                style = colors.warning | curses.A_BOLD
            elif ch in ("✧", "⋆", "✳", "✴"):
                style = colors.special | curses.A_BOLD
            elif ch in ("·", "˚", "˙"):
                style = curses.A_DIM
            elif ch == "▓":
                style = colors.special | curses.A_BOLD
            elif ch in ("▒", "░"):
                style = (colors.warning if row_idx <= 2 else colors.special) | curses.A_BOLD
            elif ch in ("█", "▄", "▀"):
                if cycle in (5, 6) and (row_idx in (1, 2, 3)) and (9 <= col_offset <= 17):
                    style = colors.special | curses.A_BOLD
                elif cycle in (10, 11) and row_idx == 5 and (11 <= col_offset <= 19):
                    style = colors.active | curses.A_BOLD
                else:
                    style = colors.accent | curses.A_BOLD
            else:
                style = colors.accent
            put(win, top + row_idx, left + col_offset, ch, style)
            col_offset += w
    return True


def prompt(win, title: str, label: str, placeholder: str = "") -> str | None:
    value = ""
    frame = 0
    curses.noecho()
    set_cursor(1)
    try:
        while True:
            height, width = win.getmaxyx()
            if height < MIN_HEIGHT or width < MIN_WIDTH:
                win.erase()
                put(win, 0, 0, "터미널 크기를 늘려 주세요. Esc 취소", curses.A_BOLD)
                win.refresh()
                if win.get_wch() == "\x1b":
                    return None
                continue
            colors = palette()
            box_w = min(60, width - 4)
            box_h = 6
            top = max(1, height - box_h - 2)
            left = max(2, (width - box_w) // 2)

            draw_t(win, frame, colors)

            # Modern rounded prompt modal
            put(win, top, left, "╭─ " + clip(title, box_w - 6) + " " + "─" * max(0, box_w - cell_width(title) - 6) + "╮", colors.special)
            for r in range(1, box_h - 1):
                put(win, top + r, left, "│" + " " * (box_w - 2) + "│", colors.special)
            put(win, top + box_h - 1, left, "╰" + "─" * (box_w - 2) + "╯", colors.special)

            start = left + 2 + cell_width(label) + 2
            put(win, top + 1, left + 2, f"{label} ›", colors.accent)
            put(win, top + 1, start, value or placeholder, curses.A_BOLD if value else curses.A_DIM)
            put(win, top + 3, left + 2, "Enter 확인  ·  Esc 취소  ·  Ctrl+U 지우기", curses.A_DIM)

            try:
                win.move(top + 1, min(left + box_w - 2, start + cell_width(value)))
            except curses.error:
                pass
            win.refresh()
            win.timeout(85)
            try:
                key = win.get_wch()
            except curses.error:
                frame = (frame + 1) % len(T_FRAMES)
                continue
            finally:
                win.timeout(-1)
            if key in ("\n", "\r", curses.KEY_ENTER):
                return value.strip()
            if key == "\x1b":
                return None
            if key in ("\b", "\x7f", curses.KEY_BACKSPACE):
                value = value[:-1]
            elif key == "\x15":
                value = ""
            elif isinstance(key, str) and key.isprintable() and len(value) < 60:
                value += key
    finally:
        set_cursor(0)


def confirm(win, text: str) -> bool:
    height, width = win.getmaxyx()
    colors = palette()
    box_w = min(56, width - 4)
    top = height - 4
    left = max(2, (width - box_w) // 2)
    put(win, top, left, "╭─ ⚠️ 확인 " + "─" * max(0, box_w - 12) + "╮", colors.warning)
    put(win, top + 1, left, "│  " + fit(text, box_w - 6) + "  │", colors.warning)
    put(win, top + 2, left, "│  " + fit("[ y: 진행 ]    [ n/Esc: 취소 ]", box_w - 6) + "  │", curses.A_DIM)
    put(win, top + 3, left, "╰" + "─" * (box_w - 2) + "╯", colors.warning)
    win.refresh()
    key = win.get_wch()
    return key in ("y", "Y")


def panel(win, title: str, lines: list[str]) -> None:
    height, width = win.getmaxyx()
    win.erase()
    colors = palette()
    box_w = min(68, max(36, width - 4))
    box_h = min(height - 2, len(lines) + 4)
    top = max(1, (height - box_h) // 2)
    left = max(1, (width - box_w) // 2)

    # Modern rounded box
    put(win, top, left, "╭─ " + clip(title, box_w - 6) + " " + "─" * max(0, box_w - cell_width(title) - 6) + "╮", colors.accent)
    for r in range(1, box_h - 1):
        put(win, top + r, left, "│" + " " * (box_w - 2) + "│", colors.accent)
    put(win, top + box_h - 1, left, "╰" + "─" * (box_w - 2) + "╯", colors.accent)

    for i, line in enumerate(lines[:box_h - 3]):
        put(win, top + 1 + i, left + 2, clip(line, box_w - 4), 0)

    put(win, top + box_h - 2, left + 2, fit("아무 키나 누르면 돌아갑니다", box_w - 4), curses.A_DIM)
    win.refresh()
    win.get_wch()


def detail(item: Item) -> list[str]:
    if item.kind == "sessions":
        windows, attached, created, activity, path = item.fields
        return [f"이름        {item.name}", f"창          {windows}개", f"클라이언트  {attached}명", f"생성        {datetime.fromtimestamp(int(created)):%Y-%m-%d %H:%M}", f"최근 활동   {datetime.fromtimestamp(int(activity)):%Y-%m-%d %H:%M}", f"기본 경로   {path}"]
    if item.kind == "windows":
        panes, command, path = item.fields
        return [f"번호 / 이름 {item.key} / {item.name}", f"패널        {panes}개", f"현재 명령   {command}", f"현재 경로   {path}"]
    if item.kind == "panes":
        index, zoom, width, height, command, path, pid = item.fields
        return [f"ID / 번호   {item.key} / {index}", f"제목        {item.name}", f"크기        {width} × {height}", f"PID         {pid}", f"현재 명령   {command}", f"현재 경로   {path}", f"확대        {'예' if zoom == '1' else '아니요'}"]
    session, width, height, created, activity, tty = item.fields
    return [f"클라이언트  {item.name}", f"세션        {session}", f"터미널      {tty}", f"크기        {width} × {height}", f"연결 시각   {datetime.fromtimestamp(int(created)):%Y-%m-%d %H:%M}", f"최근 활동   {datetime.fromtimestamp(int(activity)):%Y-%m-%d %H:%M}"]


HELP = {
    "sessions": ["1–9 번호로 빠른 접속", "✨ n 생성  ✏ e 이름 변경  🔗 g 그룹 복제", "⏏ t/d 현재 세션 분리 (Detach)  🗑 x 종료", "→/Space 창 목록  C 클라이언트"],
    "windows": ["✨ n 생성  ✏ e 이름 변경  🗑 x 종료", "⏏ t/d 현재 세션 분리 (Detach)", "m 번호 이동  s 교환  l 연결  u 해제", "b 새 세션으로 분리  →/Space 패널"],
    "panes": ["v 좌우 / h 상하 분할  ✏ e 제목  🔍 z 확대", "⏏ t/d 현재 세션 분리 (Detach)", "H/J/K/L 크기 조절  🗑 x 종료  R 회전", "b 새 창  m 다른 창에 합치기  [ 복사 모드  y 복사"],
    "clients": ["⏏ t 현재 세션 분리  d 선택 클라이언트 분리", "s 다른 세션으로 이동", "D 선택 항목 외의 클라이언트 모두 분리"],
}


def help_screen(win, view: str) -> None:
    panel(win, "🧭  t · TMUX 워크스페이스", ["세션·창·패널·연결을 한곳에서 관리합니다.", "", *HELP[view], "", "↑/↓·j/k 이동  Enter 선택  / 검색  i 정보", "← 이전  : 명령 팔레트  ? 도움말  q 나가기", "애니메이션 끄기: T_NO_ANIMATION=1 t"])


def action(success: str, *args: str) -> str:
    result = tmux(*args)
    return f"✅  {success}" if not result.returncode else f"❌  {error(result)}"


def session_name_error(name: str, original: str | None = None) -> str | None:
    if not name:
        return "세션 이름을 입력해 주세요."
    if any(character in name for character in (".", ":")):
        return "세션 이름에는 마침표(.)와 콜론(:)을 사용할 수 없습니다."
    existing = tmux("has-session", "-t", f"={name}")
    if name != original and existing.returncode == 0:
        return f"‘{name}’ 세션이 이미 있습니다."
    return None


def separate_window(source: str, name: str) -> str:
    validation = session_name_error(name)
    if validation:
        return f"⚠️  {validation}"
    created = tmux("new-session", "-d", "-P", "-F", "#{window_id}", "-s", name)
    if created.returncode:
        return f"❌  {error(created)}"
    placeholder = created.stdout.strip()
    moved = tmux("move-window", "-s", source, "-t", f"{name}:")
    if moved.returncode:
        tmux("kill-session", "-t", name)
        return f"❌  {error(moved)}"
    tmux("kill-window", "-t", placeholder)
    return f"✅  ‘{name}’ 세션으로 창을 분리했습니다."


def toggle(option: str) -> str:
    result = tmux("show-options", "-gv", option)
    if result.returncode: return f"❌  {error(result)}"
    value = "off" if result.stdout.strip() == "on" else "on"
    return action(f"{option}: {value}", "set-option", "-g", option, value)


def command_menu(win) -> str | None:
    choices = [
        ("detach", "⏏️  현재 세션 분리 (Detach)"),
        ("1", "🔄 설정 다시 읽기"),
        ("2", "🖱 마우스 모드 전환"),
        ("3", "📊 상태줄 전환"),
        ("4", "🔢 창 번호 자동정렬 전환"),
        ("5", "ℹ️ 서버 정보"),
        ("6", "☠️ 전체 서버 종료"),
    ]
    selected = 0
    frame = 0
    while True:
        win.erase()
        colors = palette()
        animated = draw_t(win, frame, colors)
        height, width = win.getmaxyx()
        box_w = min(54, width - 4)
        box_h = len(choices) + 4
        top = 8 if animated else max(1, (height - box_h) // 2)
        left = max(2, (width - box_w) // 2)

        # Rounded command box
        put(win, top, left, "╭─ ⌘ 명령 팔레트 " + "─" * max(0, box_w - 18) + "╮", colors.accent)
        for r in range(1, box_h - 1):
            put(win, top + r, left, "│" + " " * (box_w - 2) + "│", colors.accent)
        put(win, top + box_h - 1, left, "╰" + "─" * (box_w - 2) + "╯", colors.accent)

        for i, (_, text) in enumerate(choices):
            is_sel = (i == selected)
            indicator = "❯ " if is_sel else "  "
            row_text = indicator + text
            row_style = colors.selected if is_sel else 0
            put(win, top + 1 + i, left + 2, fit(row_text, box_w - 4), row_style)

        put(win, top + box_h - 2, left + 2, fit("↑/↓ 선택 · Enter 실행 · Esc 닫기", box_w - 4), curses.A_DIM)
        win.refresh()
        win.timeout(85)
        try:
            key = win.get_wch()
        except curses.error:
            frame = (frame + 1) % len(T_FRAMES)
            continue
        finally:
            win.timeout(-1)
        if key == "\x1b":
            return None
        if key in ("d", "t"):
            return "detach"
        if key in (curses.KEY_UP, "k"):
            selected = (selected - 1) % len(choices)
        elif key in (curses.KEY_DOWN, "j"):
            selected = (selected + 1) % len(choices)
        elif key in ("\n", "\r", curses.KEY_ENTER):
            return choices[selected][0]


def copy_pane(pane: str) -> str:
    result = tmux("capture-pane", "-p", "-t", pane)
    if result.returncode: return f"❌  {error(result)}"
    tmux("set-buffer", "--", result.stdout)
    commands = [["wl-copy"], ["xclip", "-selection", "clipboard"], ["xsel", "--clipboard", "--input"], ["pbcopy"]]
    for command in commands:
        if shutil.which(command[0]) and subprocess.run(command, input=result.stdout, text=True, capture_output=True, check=False).returncode == 0:
            return "✅  시스템 클립보드와 tmux 버퍼에 복사했습니다."
    return "✅  tmux 버퍼에 복사했습니다."


def current_client() -> str | None:
    if not os.environ.get("TMUX"): return None
    result = tmux("display-message", "-p", "#{client_name}")
    return result.stdout.strip() if not result.returncode else None


def line_for(item: Item, selected: bool, width: int, number: int | None = None) -> tuple[str, int]:
    mark = "❯" if selected else " "
    colors = palette()
    avail_w = max(10, min(64, width - 4))
    if item.kind == "sessions":
        windows, attached, *_ = item.fields
        icon = "🟢" if item.active else "⚪"
        shortcut = f"[{number}]" if number is not None else "   "
        name_w = min(22, max(8, avail_w - 26))
        name_str = fit(item.name, name_w)
        win_str = f"{windows}창"
        status_str = f"접속 {attached}명" if item.active else "대기"
        text = f"{mark} {shortcut} {icon} {name_str}  ·  🪟 {win_str:<4} ·  {status_str}"
        return text, colors.active if (item.active and not selected) else 0
    if item.kind == "windows":
        panes, command, _ = item.fields
        icon = "🟢" if item.active else "⚪"
        name_w = min(20, max(8, avail_w - 24))
        name_str = fit(item.name, name_w)
        text = f"{mark}  {icon}  {item.key}: {name_str}  ·  ▦ {panes}패널  ·  {command}"
        return text, colors.active if (item.active and not selected) else 0
    if item.kind == "panes":
        index, zoom, pane_width, pane_height, command, *_ = item.fields
        icon = "🔍" if zoom == "1" else "🟢" if item.active else "▦"
        name_w = min(18, max(8, avail_w - 26))
        name_str = fit(item.name, name_w)
        text = f"{mark}  {icon}  {index}: {name_str}  ·  {pane_width}×{pane_height}  ·  {command}"
        return text, colors.active if (item.active and not selected) else 0
    session, pane_width, pane_height, *_ = item.fields
    text = f"{mark}  💻  {fit(item.name, min(20, max(8, avail_w - 22)))}  ·  {session}  ·  {pane_width}×{pane_height}"
    return text, colors.active if not selected else 0


def picker(win) -> tuple[str, str | None] | None:
    set_cursor(0); win.keypad(True)
    view, session, window = "sessions", None, None
    selected = {name: 0 for name in ("sessions", "windows", "panes", "clients")}
    message = ""
    items: list[Item] = []
    loaded_context: tuple[str, str | None, str | None] | None = None
    last_load = 0.0
    animation_frame = 0
    while True:
        context = (view, session, window)
        now = time.monotonic()
        if context != loaded_context or now - last_load >= 1.0:
            try:
                items = load_items(view, session, window)
            except RuntimeError as exc:
                items, message = [], f"❌  {exc}"
            loaded_context = context
            last_load = now
        selected[view] = min(selected[view], max(0, len(items) - 1)); height, width = win.getmaxyx(); colors = palette(); win.erase()
        if height < MIN_HEIGHT or width < MIN_WIDTH:
            put(win, 0, 0, f"터미널이 너무 작습니다 ({width}×{height}). 최소 {MIN_WIDTH}×{MIN_HEIGHT}", colors.warning)
            put(win, 1, 0, "크기를 늘리거나 q를 눌러 종료하세요.", curses.A_DIM)
            win.refresh()
            if win.get_wch() in ("q", "\x1b"):
                return None
            continue
        crumb = "🧭 t / " + ("💻 클라이언트" if view == "clients" else "세션" + (f" / {session}" if session else "") + (f" / 🪟 {window}" if window else ""))
        descriptions = {"sessions": "tmux 워크스페이스를 만들고 전환합니다", "windows": f"‘{session}’의 창을 관리합니다", "panes": f"‘{session}:{window}’의 패널을 관리합니다", "clients": "연결된 터미널을 관리합니다"}
        animated = draw_t(win, animation_frame, colors)
        header = 8 if animated else 1
        list_start = header + 4
        put(win, header, 2, crumb, colors.accent); put(win, header + 1, 2, descriptions[view], curses.A_DIM); put(win, header + 2, 2, "─" * min(64, width - 4), curses.A_DIM)
        visible = max(1, height - list_start - 3); scroll = max(0, selected[view] - visible + 1)
        for row, item in enumerate(items[scroll:scroll + visible]):
            index = scroll + row; text, style = line_for(item, index == selected[view], width, index + 1 if view == "sessions" else None)
            put(win, list_start + row, 2, fit(text, min(64, width - 4)) if index == selected[view] else text, colors.selected if index == selected[view] else style)
        if not items: put(win, list_start, 2, "📭  표시할 항목이 없습니다." + (" n을 눌러 생성하세요." if view == "sessions" else ""), colors.warning)
        if message: put(win, height - 3, 2, message, colors.danger if message.startswith("❌") else colors.warning)
        is_in_tmux = current_client() is not None
        detach_hint = "⏏ t 분리  " if is_in_tmux else ""
        footer = f"{detach_hint}1-9 빠른 접속  ↵ 선택  n 생성  e 이름  : 명령  ? 도움말" if view == "sessions" else f"{detach_hint}↵ 선택  n 생성  e 이름  ← 이전  : 명령  ? 도움말  q 나가기"
        put(win, height - 2, 2, footer, curses.A_DIM)
        win.refresh()
        win.timeout(85)
        try:
            key = win.get_wch()
        except curses.error:
            key = None
        finally:
            win.timeout(-1)
        if key is None:
            animation_frame = (animation_frame + 1) % len(T_FRAMES)
            continue
        last_load = 0.0
        message = ""
        if view == "sessions" and isinstance(key, str) and key in "123456789":
            shortcut_index = int(key) - 1
            if shortcut_index < len(items):
                return "connect", items[shortcut_index].name
            message = f"⚠️  {key}번 세션이 없습니다."
            continue
        if key in (curses.KEY_UP, "k") and items: selected[view] = (selected[view] - 1) % len(items); continue
        if key in (curses.KEY_DOWN, "j") and items: selected[view] = (selected[view] + 1) % len(items); continue
        if key in (curses.KEY_LEFT, "\b", "\x7f"):
            if view == "panes": view, window = "windows", None
            elif view in ("windows", "clients"): view, session = "sessions", None
            continue
        if key in ("q", "\x1b"):
            if view == "panes": view, window = "windows", None
            elif view in ("windows", "clients"): view, session = "sessions", None
            else: return None
            continue
        if key == "?": help_screen(win, view); continue
        if key == "i" and items: panel(win, "ℹ️  상세 정보", detail(items[selected[view]])); continue
        if key == "/" and items:
            term = prompt(win, "🔎  검색", "검색", "이름 또는 명령")
            if term:
                found = next((i for i, item in enumerate(items) if term.casefold() in " ".join(detail(item)).casefold()), None)
                if found is None: message = f"⚠️  ‘{term}’을 찾지 못했습니다."
                else: selected[view] = found
            continue
        if key == ":":
            command = command_menu(win)
            if command == "detach":
                if current_client(): return "detach", None
                message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
            elif command == "1": message = action("설정을 다시 읽었습니다.", "source-file", str(Path("~/.tmux.conf").expanduser()))
            elif command == "2": message = toggle("mouse")
            elif command == "3": message = toggle("status")
            elif command == "4": message = toggle("renumber-windows")
            elif command == "5":
                info = tmux("info"); panel(win, "ℹ️  tmux 서버 정보", (info.stdout or error(info)).splitlines())
            elif command == "6":
                typed = prompt(win, "☠️  전체 서버 종료", "확인", "KILL 입력")
                if typed == "KILL": tmux("kill-server"); return None
                if typed is not None: message = "서버 종료를 취소했습니다."
            continue
        if key == "t" and view != "clients":
            if current_client(): return "detach", None
            message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
            continue
        if key == "d" and view in ("sessions", "windows", "panes"):
            if current_client(): return "detach", None
            message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
            continue
        item = items[selected[view]] if items else None
        if view == "sessions":
            if key == "C": view = "clients"
            elif key == "n":
                name = prompt(win, "✨  새 세션", "이름", "예: work")
                if name is not None:
                    validation = session_name_error(name)
                    if validation: message = f"⚠️  {validation}"
                    else:
                        result = tmux("new-session", "-d", "-s", name)
                        if result.returncode: message = f"❌  {error(result)}"
                        else: return "connect", name
            elif key == "e" and item:
                name = prompt(win, "✏️  세션 이름 변경", "새 이름", item.name)
                if name is not None and name != item.name:
                    validation = session_name_error(name, item.name)
                    message = f"⚠️  {validation}" if validation else action(f"‘{name}’으로 변경했습니다.", "rename-session", "-t", item.name, name)
            elif key == "g" and item:
                name = prompt(win, "🔗  그룹 세션 복제", "새 이름", f"{item.name}-copy")
                if name is not None:
                    validation = session_name_error(name)
                    message = f"⚠️  {validation}" if validation else action("그룹 세션을 만들었습니다.", "new-session", "-d", "-t", item.name, "-s", name)
            elif key in ("x", "X") and item:
                text = f"‘{item.name}’ 세션을 종료할까요?" if key == "x" else f"‘{item.name}’ 외의 모든 세션을 종료할까요?"
                if confirm(win, text): message = action("세션을 종료했습니다.", "kill-session", *( ["-t", item.name] if key == "x" else ["-a", "-t", item.name]))
            elif key in (curses.KEY_RIGHT, " ") and item: session, view = item.name, "windows"
            elif key in ("\n", "\r", curses.KEY_ENTER) and item: return "connect", item.name
        elif view == "windows" and session:
            target = f"{session}:{item.key}" if item else ""
            if key == "n": message = action("새 창을 만들었습니다.", "new-window", "-d", "-t", f"{session}:")
            elif key == "e" and item:
                name = prompt(win, "✏️  창 이름 변경", "새 이름", item.name)
                if name: message = action("창 이름을 변경했습니다.", "rename-window", "-t", target, name)
            elif key == "x" and item and confirm(win, f"‘{item.name}’ 창을 종료할까요?"): message = action("창을 종료했습니다.", "kill-window", "-t", target)
            elif key in ("m", "s") and item:
                number = prompt(win, "↕  창 이동" if key == "m" else "🔀  창 교환", "대상 번호", "예: 2")
                if number: message = action("창 위치를 변경했습니다.", "move-window" if key == "m" else "swap-window", "-s", target, "-t", f"{session}:{number}")
            elif key == "l" and item:
                other = prompt(win, "🔗  다른 세션에 연결", "대상 세션", "세션 이름")
                if other: message = action("창을 연결했습니다.", "link-window", "-s", target, "-t", f"{other}:")
            elif key == "u" and item and confirm(win, "이 창의 현재 연결을 해제할까요?"): message = action("연결을 해제했습니다.", "unlink-window", "-t", target)
            elif key == "b" and item:
                name = prompt(win, "📤  새 세션으로 분리", "세션 이름", f"{session}-{item.key}")
                if name: message = separate_window(target, name)
            elif key in (curses.KEY_RIGHT, " ") and item: window, view = item.key, "panes"
            elif key in ("\n", "\r", curses.KEY_ENTER) and item: return "connect", target
        elif view == "panes" and item:
            if key in ("v", "h"): message = action("패널을 분할했습니다.", "split-window", "-d", "-h" if key == "v" else "-v", "-t", item.key)
            elif key == "e":
                name = prompt(win, "✏️  패널 제목 변경", "제목", item.name)
                if name: message = action("제목을 변경했습니다.", "select-pane", "-t", item.key, "-T", name)
            elif key == "x" and confirm(win, "이 패널과 실행 중인 작업을 종료할까요?"): message = action("패널을 종료했습니다.", "kill-pane", "-t", item.key)
            elif key == "z": message = action("확대 상태를 전환했습니다.", "resize-pane", "-Z", "-t", item.key)
            elif key in ("H", "J", "K", "L"):
                direction = {"H": "-L", "J": "-D", "K": "-U", "L": "-R"}[key]
                message = action("패널 크기를 조절했습니다.", "resize-pane", direction, "5", "-t", item.key)
            elif key == "R": message = action("패널 배치를 회전했습니다.", "rotate-window", "-t", f"{session}:{window}")
            elif key == "b": message = action("패널을 새 창으로 분리했습니다.", "break-pane", "-d", "-s", item.key)
            elif key == "m":
                other = prompt(win, "📥  다른 창에 합치기", "대상", "세션:창번호")
                if other: message = action("패널을 합쳤습니다.", "join-pane", "-d", "-s", item.key, "-t", other)
            elif key == "y": message = copy_pane(item.key)
            elif key == "[":
                result = tmux("copy-mode", "-t", item.key)
                if result.returncode: message = f"❌  {error(result)}"
                else:
                    tmux("select-pane", "-t", item.key)
                    return "connect", f"{session}:{window}"
            elif key in ("\n", "\r", curses.KEY_ENTER):
                tmux("select-pane", "-t", item.key)
                return "connect", f"{session}:{window}"
        elif view == "clients" and item:
            if key == "t":
                if current_client(): return "detach", None
                message = "tmux 안에서 실행 중일 때만 분리할 수 있습니다."
            elif key == "d" and confirm(win, f"‘{item.name}’을 분리할까요?"): message = action("클라이언트를 분리했습니다.", "detach-client", "-t", item.key)
            elif key == "D" and confirm(win, f"‘{item.name}’만 남기고 다른 클라이언트를 모두 분리할까요?"): message = action("다른 클라이언트를 모두 분리했습니다.", "detach-client", "-a", "-t", item.key)
            elif key == "s":
                other = prompt(win, "🔀  클라이언트 이동", "대상 세션", item.fields[0])
                if other: message = action("클라이언트를 이동했습니다.", "switch-client", "-c", item.key, "-t", other)


def main() -> int:
    if not sys.stdin.isatty() or not sys.stdout.isatty():
        print("t: 대화형 터미널에서 실행해 주세요.", file=sys.stderr); return 1
    client = current_client()

    result = curses.wrapper(picker)
    if not result: return 0
    operation, target = result
    command = ["detach-client", "-t", client] if operation == "detach" and client else ["switch-client", "-c", client, "-t", target or ""] if client else ["attach-session", "-t", target or ""]
    completed = tmux(*command)
    if completed.returncode:
        print(f"t: tmux 작업에 실패했습니다. {error(completed)}", file=sys.stderr); return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
