package ui

import "github.com/charmbracelet/lipgloss"

// Palette. lipgloss degrades these automatically on terminals without
// truecolor.
var (
	cFg       = lipgloss.Color("#d4d4d8")
	cDim      = lipgloss.Color("#71717a")
	cFaint    = lipgloss.Color("#3f3f46")
	cAccent   = lipgloss.Color("#7aa2f7")
	cAccent2  = lipgloss.Color("#bb9af7")
	cGreen    = lipgloss.Color("#9ece6a")
	cRed      = lipgloss.Color("#f7768e")
	cYellow   = lipgloss.Color("#e0af68")
	cCyan     = lipgloss.Color("#7dcfff")
	cAddBg    = lipgloss.Color("#16301f")
	cAddBgHi  = lipgloss.Color("#1f4a2d")
	cDelBg    = lipgloss.Color("#3a1a20")
	cDelBgHi  = lipgloss.Color("#5a2530")
	cCursorBg = lipgloss.Color("#2a2f45")
	cSelBg    = lipgloss.Color("#33304a")
	cHeaderBg = lipgloss.Color("#1f2335")
	cBorder   = lipgloss.Color("#3b3f51")
)

var (
	sDim      = lipgloss.NewStyle().Foreground(cDim)
	sFaint    = lipgloss.NewStyle().Foreground(cFaint)
	sBold     = lipgloss.NewStyle().Bold(true).Foreground(cFg)
	sAccent   = lipgloss.NewStyle().Foreground(cAccent)
	sAccentB  = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sAccent2  = lipgloss.NewStyle().Foreground(cAccent2)
	sGreen    = lipgloss.NewStyle().Foreground(cGreen)
	sRed      = lipgloss.NewStyle().Foreground(cRed)
	sYellow   = lipgloss.NewStyle().Foreground(cYellow)
	sCyan     = lipgloss.NewStyle().Foreground(cCyan)
	sFg       = lipgloss.NewStyle().Foreground(cFg)
	sSection  = lipgloss.NewStyle().Foreground(cAccent2).Bold(true)
	sKey      = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sChip     = lipgloss.NewStyle().Foreground(lipgloss.Color("#1a1b26")).Background(cAccent).Bold(true).Padding(0, 1)
	sChipDim  = lipgloss.NewStyle().Foreground(cFg).Background(cFaint).Padding(0, 1)
	sBanner   = lipgloss.NewStyle().Foreground(lipgloss.Color("#1a1b26")).Background(cYellow).Bold(true)
	sErr      = lipgloss.NewStyle().Foreground(cRed).Bold(true)
	sStatus   = lipgloss.NewStyle().Foreground(cFg).Background(cHeaderBg)
	sStatusHi = lipgloss.NewStyle().Foreground(cAccent).Background(cHeaderBg).Bold(true)
)

func statusColor(state string) lipgloss.Style {
	switch state {
	case "reviewed":
		return sGreen
	case "attention":
		return sYellow
	}
	return sDim
}

func commentStatusStyle(st string) lipgloss.Style {
	switch st {
	case "approved":
		return sGreen
	case "posted":
		return sCyan
	case "dismissed":
		return sFaint
	case "edited":
		return sAccent
	case "posting":
		return sYellow
	}
	return sAccent2
}

func severityStyle(sev string) lipgloss.Style {
	switch sev {
	case "blocker":
		return sErr
	case "major":
		return sRed
	case "minor":
		return sYellow
	case "question":
		return sCyan
	}
	return sDim
}
