package main

import (
	"github.com/charmbracelet/lipgloss"
)

type Theme struct {
	HeaderBar       lipgloss.Style
	Breadcrumb      lipgloss.Style
	DiskUsage       lipgloss.Style
	ColumnHeader    lipgloss.Style
	ColumnBorder    lipgloss.Style
	CursorRow       lipgloss.Style
	MarkedRow       lipgloss.Style
	NormalRow       lipgloss.Style
	DirText         lipgloss.Style
	ExecText        lipgloss.Style
	DocText         lipgloss.Style
	DimText         lipgloss.Style
	PreviewBox      lipgloss.Style
	PreviewHeader   lipgloss.Style
	StatusBar       lipgloss.Style
	FKeyNum         lipgloss.Style
	FKeyLabel       lipgloss.Style
	ModalBox        lipgloss.Style
	DangerModalBox  lipgloss.Style
}

func DefaultTheme() Theme {
	// Sophisticated Tokyo Night / Dark Slate Pro Luxury Palette
	cBgDark        := lipgloss.Color("#16161e")
	cSurface       := lipgloss.Color("#1f2335")
	cSurfaceBorder := lipgloss.Color("#292e42")
	cBorder        := lipgloss.Color("#3b4261")
	cMuted         := lipgloss.Color("#565f89")
	cText          := lipgloss.Color("#c0caf5")
	cTextBright    := lipgloss.Color("#ffffff")
	cCursorBg      := lipgloss.Color("#283457")
	cMarkedBg      := lipgloss.Color("#3b382f")
	cMarkedText    := lipgloss.Color("#ffc777")
	cBlue          := lipgloss.Color("#7aa2f7")
	cCyan          := lipgloss.Color("#7dcfff")
	cMint          := lipgloss.Color("#73daca")
	cGreen         := lipgloss.Color("#9ece6a")
	cPurple        := lipgloss.Color("#bb9af7")
	cRed           := lipgloss.Color("#f7768e")

	return Theme{
		HeaderBar: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cText).
			Bold(true),

		Breadcrumb: lipgloss.NewStyle().
			Foreground(cCyan).
			Bold(true),

		DiskUsage: lipgloss.NewStyle().
			Foreground(cGreen).
			Bold(false),

		ColumnHeader: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cBlue).
			Bold(true),

		ColumnBorder: lipgloss.NewStyle().
			Foreground(cBorder),

		CursorRow: lipgloss.NewStyle().
			Background(cCursorBg).
			Foreground(cTextBright).
			Bold(true),

		MarkedRow: lipgloss.NewStyle().
			Background(cMarkedBg).
			Foreground(cMarkedText).
			Bold(true),

		NormalRow: lipgloss.NewStyle().
			Foreground(cText),

		DirText: lipgloss.NewStyle().
			Foreground(cCyan).
			Bold(true),

		ExecText: lipgloss.NewStyle().
			Foreground(cMint).
			Bold(true),

		DocText: lipgloss.NewStyle().
			Foreground(cText),

		DimText: lipgloss.NewStyle().
			Foreground(cMuted),

		PreviewBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cBorder).
			Background(cBgDark),

		PreviewHeader: lipgloss.NewStyle().
			Foreground(cPurple).
			Bold(true),

		StatusBar: lipgloss.NewStyle().
			Background(cSurface).
			Foreground(cText),

		FKeyNum: lipgloss.NewStyle().
			Background(cBorder).
			Foreground(cCyan).
			Bold(true),

		FKeyLabel: lipgloss.NewStyle().
			Background(cSurfaceBorder).
			Foreground(cMuted),

		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cPurple).
			Background(cBgDark).
			Padding(1, 2),

		DangerModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cRed).
			Background(cBgDark).
			Padding(1, 2),
	}
}
