package ui

import (
	"reflect"
	"regexp"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
)

// Most terminals send the same thing for enter and shift+enter. Like Claude
// Code, peak asks the terminal (and tmux, with extended-keys on) to report
// modified keys distinctly: xterm's modifyOtherKeys, level 1, which only
// changes keys that have no code of their own, so everything else arrives
// as before. Bubble Tea v1 doesn't know those codes and passes them on as
// unknown sequences; extendedKey turns the ones peak cares about back into
// ordinary key messages.

// ExtKeysOn and ExtKeysOff are written to the terminal when peak starts and
// quits.
const (
	ExtKeysOn  = "\x1b[>4;1m"
	ExtKeysOff = "\x1b[>4;0m"
)

// "\x1b[27;<mod>;<code>~" (xterm) or "\x1b[<code>;<mod>u" (CSI u).
var (
	xtermKey = regexp.MustCompile(`^\x1b\[27;(\d+);(\d+)~$`)
	csiUKey  = regexp.MustCompile(`^\x1b\[(\d+);(\d+)u$`)
)

// extendedKey turns a modified-key report into a tea.KeyMsg. ok is false for
// anything else.
func extendedKey(msg tea.Msg) (tea.KeyMsg, bool) {
	v := reflect.ValueOf(msg)
	if !v.IsValid() || v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 || v.Type().Name() != "unknownCSISequenceMsg" {
		return tea.KeyMsg{}, false
	}
	return parseExtendedKey(string(v.Bytes()))
}

func parseExtendedKey(seq string) (tea.KeyMsg, bool) {
	var mod, code int
	if m := xtermKey.FindStringSubmatch(seq); m != nil {
		mod, _ = strconv.Atoi(m[1])
		code, _ = strconv.Atoi(m[2])
	} else if m := csiUKey.FindStringSubmatch(seq); m != nil {
		code, _ = strconv.Atoi(m[1])
		mod, _ = strconv.Atoi(m[2])
	} else {
		return tea.KeyMsg{}, false
	}
	bits := mod - 1 // 1 shift, 2 alt, 4 ctrl
	shift, alt := bits&1 != 0, bits&2 != 0
	switch code {
	case 13: // enter: shift+enter (or alt+enter) means a new line
		if shift || alt {
			return tea.KeyMsg{Type: tea.KeyEnter, Alt: true}, true
		}
		return tea.KeyMsg{Type: tea.KeyEnter}, true
	case 9:
		if shift {
			return tea.KeyMsg{Type: tea.KeyShiftTab}, true
		}
		return tea.KeyMsg{Type: tea.KeyTab, Alt: alt}, true
	case 27:
		return tea.KeyMsg{Type: tea.KeyEsc, Alt: alt}, true
	case 127, 8:
		return tea.KeyMsg{Type: tea.KeyBackspace, Alt: alt}, true
	}
	if code >= 32 && code < 0x110000 && bits&4 == 0 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{rune(code)}, Alt: alt}, true
	}
	return tea.KeyMsg{}, false
}
