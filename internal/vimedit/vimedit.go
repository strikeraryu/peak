// Package vimedit is a small vim-style text editor engine: the text, a
// cursor, insert / normal / visual modes, the common motions and operators,
// and undo. It knows nothing about drawing or about peak; the comment box
// feeds it keys and draws what it holds.
//
// Supported (counts work wherever vim takes one):
//
//	insert   typing, enter, backspace, delete, tab, arrows, home/end, esc
//	move     h j k l, w b e, 0 ^ $, gg G
//	edit     x D C J p P u ctrl+r, dd cc yy >> <<
//	operator d c y > <  with any motion, plus iw (inner word)
//	insert   i a I A o O
//	visual   v V; moves extend it; d x y c > < act on it; esc leaves
//
// Anything else in normal or visual mode does nothing, so a stray key never
// ends up in the text.
package vimedit

import (
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// Mode is the editor's mode.
type Mode int

const (
	Normal Mode = iota
	Insert
	Visual     // characters (v)
	VisualLine // whole lines (V)
)

func (m Mode) String() string {
	return [...]string{"NORMAL", "INSERT", "VISUAL", "VISUAL LINE"}[m]
}

// Pos is a place in the text: a line and a character (rune) index.
type Pos struct{ Row, Col int }

func (a Pos) less(b Pos) bool { return a.Row < b.Row || a.Row == b.Row && a.Col < b.Col }

type snapshot struct {
	lines [][]rune
	cur   Pos
}

type register struct {
	text     string
	linewise bool
}

// Editor holds the text and the vim state.
type Editor struct {
	lines [][]rune
	cur   Pos
	want  int // screen column j/k aim for (vim's curswant); -1 = end of line
	mode  Mode
	anch  Pos // visual mode anchor

	// A normal-mode command being typed: [count] [op [count]] [g|i] key.
	count1, count2 string
	op             rune
	prefix         rune // 'g' (gg), 'i' (iw) or 'a' (aw) waiting for the next key

	reg        register
	undo, redo []snapshot
	insStart   *snapshot // text when insert mode began, for one undo step
	autoIndent int       // row whose indent was added by enter/o, -1 = none

	// For a counted insert (3i, 2o): what was typed, to type it again.
	insCount int
	insKind  rune
	insLog   []string
	insMoved bool

	// insAt is where typing began (or the cursor last moved to with an
	// arrow): vim's ctrl+u and ctrl+w stop there once.
	insAt    Pos
	insAtSet bool

	shifts int // 3> in visual mode shifts three times

	// OnYank, if set, gets every yanked text (y, yy, visual y).
	OnYank func(text string)
}

// New makes an editor holding text, in the given mode, with the cursor at
// the end of the text.
func New(text string, mode Mode) *Editor {
	e := &Editor{autoIndent: -1}
	e.SetText(text)
	last := len(e.lines) - 1
	e.cur = Pos{last, len(e.lines[last])}
	e.mode = Insert
	if mode != Insert {
		e.toNormal()
	}
	e.setWant()
	return e
}

// SetText replaces the text (clears undo).
func (e *Editor) SetText(text string) {
	e.lines = nil
	for _, l := range strings.Split(text, "\n") {
		e.lines = append(e.lines, []rune(l))
	}
	e.undo, e.redo = nil, nil
	e.cur = Pos{}
	e.clampCursor()
}

// Text returns the text.
func (e *Editor) Text() string {
	parts := make([]string, len(e.lines))
	for i, l := range e.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// Lines returns the text's lines (do not modify).
func (e *Editor) Lines() [][]rune { return e.lines }

// Cursor returns the cursor position.
func (e *Editor) Cursor() Pos { return e.cur }

// Mode returns the current mode.
func (e *Editor) Mode() Mode { return e.mode }

// Pending is the part of a normal-mode command typed so far, e.g. "2d".
func (e *Editor) Pending() string {
	s := e.count1
	if e.op != 0 {
		s += string(e.op) + e.count2
	}
	if e.prefix != 0 {
		s += string(e.prefix)
	}
	return s
}

// Selection returns the visual selection (start <= end, end inclusive) and
// whether it is linewise; ok is false outside visual mode.
func (e *Editor) Selection() (start, end Pos, linewise, ok bool) {
	if e.mode != Visual && e.mode != VisualLine {
		return
	}
	start, end = e.anch, e.cur
	if end.less(start) {
		start, end = end, start
	}
	return start, end, e.mode == VisualLine, true
}

// ---- keys ----

// Key handles one key, named as Bubble Tea names them ("a", "esc",
// "enter", "backspace", "ctrl+r", "left", " " …).
func (e *Editor) Key(k string) {
	switch e.mode {
	case Insert:
		e.insertKey(k)
	default:
		e.normalKey(k)
	}
}

// InsertText types text at the cursor as if in insert mode (for pastes);
// in other modes it is inserted as one undoable change.
func (e *Editor) InsertText(s string) {
	if e.mode != Insert {
		e.resetCmd()
		if e.mode != Normal {
			e.mode = Normal
		}
		e.saveUndo()
		e.cur.Col = min(e.cur.Col, len(e.line()))
		e.insertString(s)
		e.clampCursor()
		return
	}
	e.insMoved = true // a paste isn't repeated by a count
	e.markInsAt()
	e.insertString(s)
}

func (e *Editor) insertString(s string) {
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		if r == '\n' || r == '\r' {
			e.splitLine(false)
			continue
		}
		e.insertRune(r)
	}
}

// ---- insert mode ----

func (e *Editor) insertKey(k string) {
	e.markInsAt()
	defer e.keepInsAt()
	if e.insCount > 1 && k != "esc" {
		e.insLog = append(e.insLog, k)
	}
	switch k {
	case "esc":
		e.leaveInsert()
		return // leaveInsert sets the column j/k aim for
	case "enter", "alt+enter", "shift+enter", "ctrl+j", "ctrl+m":
		e.dropAutoIndent()
		e.splitLine(true)
	case "backspace", "ctrl+h":
		e.dropAutoIndentIfTyped()
		if e.cur.Col > 0 {
			l := e.line()
			e.lines[e.cur.Row] = append(append([]rune{}, l[:e.cur.Col-1]...), l[e.cur.Col:]...)
			e.cur.Col--
		} else if e.cur.Row > 0 {
			prev := e.lines[e.cur.Row-1]
			col := len(prev)
			e.lines[e.cur.Row-1] = append(append([]rune{}, prev...), e.line()...)
			e.lines = append(e.lines[:e.cur.Row], e.lines[e.cur.Row+1:]...)
			e.cur = Pos{e.cur.Row - 1, col}
		}
	case "ctrl+w", "alt+backspace", "ctrl+u":
		// ctrl+w (and option+backspace, as macOS text fields do) deletes
		// the word before the cursor; ctrl+u everything before it on the
		// line. At the start of a line they join it to the one above.
		e.dropAutoIndentIfTyped()
		if e.cur.Col == 0 {
			if e.cur.Row > 0 {
				prev := e.lines[e.cur.Row-1]
				col := len(prev)
				e.lines[e.cur.Row-1] = append(append([]rune{}, prev...), e.line()...)
				e.lines = append(e.lines[:e.cur.Row], e.lines[e.cur.Row+1:]...)
				e.cur = Pos{e.cur.Row - 1, col}
			}
			break
		}
		l := e.line()
		from := 0
		if k != "ctrl+u" {
			from = e.cur.Col
			for from > 0 && class(l[from-1]) == 0 {
				from--
			}
			if from > 0 {
				c := class(l[from-1])
				for from > 0 && class(l[from-1]) == c {
					from--
				}
			}
		}
		// vim (not option+backspace) stops once where this insert began.
		if k != "alt+backspace" && e.insAt.Row == e.cur.Row && e.insAt.Col < e.cur.Col && e.insAt.Col > from {
			from = e.insAt.Col
		}
		e.lines[e.cur.Row] = append(append([]rune{}, l[:from]...), l[e.cur.Col:]...)
		e.cur.Col = from
	case "delete":
		l := e.line()
		if e.cur.Col < len(l) {
			e.lines[e.cur.Row] = append(append([]rune{}, l[:e.cur.Col]...), l[e.cur.Col+1:]...)
		} else if e.cur.Row < len(e.lines)-1 {
			e.lines[e.cur.Row] = append(append([]rune{}, l...), e.lines[e.cur.Row+1]...)
			e.lines = append(e.lines[:e.cur.Row+1], e.lines[e.cur.Row+2:]...)
		}
	case "tab":
		e.insertRune('\t')
	case "left":
		e.moveIns(Pos{e.cur.Row, max(e.cur.Col-1, 0)})
	case "right":
		e.moveIns(Pos{e.cur.Row, min(e.cur.Col+1, len(e.line()))})
	case "up", "down":
		d := -1
		if k == "down" {
			d = 1
		}
		if r := e.cur.Row + d; r >= 0 && r < len(e.lines) {
			sc := screenCol(e.line(), e.cur.Col)
			e.dropAutoIndent()
			e.moveIns(Pos{r, colAt(e.lines[r], sc)})
		}
	case "home", "ctrl+a": // ctrl+a / ctrl+e as in macOS text fields (not vim's)
		e.moveIns(Pos{e.cur.Row, 0})
	case "end", "ctrl+e":
		e.moveIns(Pos{e.cur.Row, len(e.line())})
	default:
		rs := []rune(k)
		if k == "space" {
			rs = []rune{' '}
		}
		// A printable key arrives as its own text; named keys (ctrl+…,
		// f1, …) are longer than one rune and ignored.
		if len(rs) == 1 && unicode.IsPrint(rs[0]) {
			e.insertRune(rs[0])
		}
	}
	e.setWant()
}

// moveIns moves the cursor in insert mode; moving cancels a count's repeat.
func (e *Editor) moveIns(p Pos) {
	if p != e.cur {
		e.insMoved = true
	}
	e.cur = p
	e.insAt = p
}

// markInsAt records where typing began, at the first key of an insert.
func (e *Editor) markInsAt() {
	if !e.insAtSet {
		e.insAt, e.insAtSet = e.cur, true
	}
}

// keepInsAt moves the insert start back when deleting went past it.
func (e *Editor) keepInsAt() {
	if e.cur.Row < e.insAt.Row || (e.cur.Row == e.insAt.Row && e.cur.Col < e.insAt.Col) {
		e.insAt = e.cur
	}
}

func (e *Editor) insertRune(r rune) {
	e.dropAutoIndentIfTyped()
	l := e.line()
	nl := make([]rune, 0, len(l)+1)
	nl = append(append(append(nl, l[:e.cur.Col]...), r), l[e.cur.Col:]...)
	e.lines[e.cur.Row] = nl
	e.cur.Col++
}

// splitLine breaks the line at the cursor; with indent, the new line gets
// the current line's leading whitespace (vim's autoindent).
func (e *Editor) splitLine(indent bool) {
	l := e.line()
	head := append([]rune{}, l[:e.cur.Col]...)
	tail := append([]rune{}, l[e.cur.Col:]...)
	var ind []rune
	if indent {
		ind = leadingWhite(head)
		tail = tail[len(leadingWhite(tail)):] // vim drops blanks after the cursor
	}
	e.lines[e.cur.Row] = head
	nl := append(append([]rune{}, ind...), tail...)
	e.lines = append(e.lines[:e.cur.Row+1], append([][]rune{nl}, e.lines[e.cur.Row+1:]...)...)
	e.cur = Pos{e.cur.Row + 1, len(ind)}
	if len(ind) > 0 {
		e.autoIndent = e.cur.Row
	}
}

// Like vim: indent added by enter or o is removed again if you leave the
// line without typing on it.
func (e *Editor) dropAutoIndent() (dropped bool) {
	if e.autoIndent >= 0 && e.autoIndent == e.cur.Row && e.autoIndent < len(e.lines) {
		l := e.lines[e.autoIndent]
		if len(leadingWhite(l)) == len(l) && e.cur.Col == len(l) {
			e.lines[e.autoIndent] = nil
			e.cur.Col = 0
			dropped = true
		}
	}
	e.autoIndent = -1
	return dropped
}

func (e *Editor) dropAutoIndentIfTyped() { e.autoIndent = -1 }

func (e *Editor) leaveInsert() {
	e.repeatInsert()
	sc := screenCol(e.line(), e.cur.Col)
	if e.dropAutoIndent() {
		// vim aims j/k at where the cursor was before the indent went.
		e.pushInsUndo()
		e.toNormal()
		e.want = sc
		return
	}
	e.pushInsUndo()
	e.cur.Col = max(e.cur.Col-1, 0)
	e.toNormal()
	e.setWant()
}

func (e *Editor) pushInsUndo() {
	if e.insStart != nil {
		if !sameLines(e.insStart.lines, e.lines) {
			e.pushUndo(*e.insStart)
		}
		e.insStart = nil
	}
}

// repeatInsert is the count of 3ihi<esc> or 2o: the typed text goes in
// count times. Moving with the arrow keys while typing cancels the repeat.
func (e *Editor) repeatInsert() {
	n, kind, log := e.insCount, e.insKind, e.insLog
	e.insCount, e.insKind, e.insLog = 0, 0, nil
	if n <= 1 || e.insMoved {
		return
	}
	for i := 1; i < n; i++ {
		if kind == 'o' || kind == 'O' {
			e.dropAutoIndent()
			e.openLine(true)
		}
		for _, k := range log {
			e.insertKey(k)
		}
	}
}

func (e *Editor) enterInsert() {
	e.insCount, e.insKind, e.insLog, e.insMoved = 0, 0, nil, false
	e.insAtSet = false
	if e.insStart == nil {
		s := e.snap()
		e.insStart = &s
	}
	e.mode = Insert
	e.resetCmd()
}

func (e *Editor) toNormal() {
	e.mode = Normal
	e.resetCmd()
	e.clampCursor()
}

// ---- normal and visual mode ----

func (e *Editor) resetCmd() { e.count1, e.count2, e.op, e.prefix = "", "", 0, 0 }

func (e *Editor) count() int {
	n := atoi(e.count1, 1) * atoi(e.count2, 1)
	return max(n, 1)
}

func (e *Editor) hasCount() bool { return e.count1 != "" || e.count2 != "" }

func atoi(s string, def int) int {
	if s == "" {
		return def
	}
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
		if n > 100000 {
			return 100000
		}
	}
	return n
}

func (e *Editor) normalKey(k string) {
	visual := e.mode == Visual || e.mode == VisualLine
	switch k {
	case "enter":
		k = "+"
	case "backspace":
		k = "\b"
	case "left":
		k = "h"
	case "right":
		k = "l"
	case "up":
		k = "k"
	case "down":
		k = "j"
	case "home":
		k = "0"
	case "end":
		k = "$"
	case "space", " ":
		k = "l"
	}
	if k == "esc" {
		if visual {
			e.toNormal()
		}
		e.resetCmd()
		return
	}
	if k == "ctrl+r" && !visual && e.op == 0 {
		n := e.count()
		e.resetCmd()
		for i := 0; i < n; i++ {
			e.redoOnce()
		}
		return
	}
	if len([]rune(k)) != 1 {
		e.resetCmd() // a named key we don't use cancels a half-typed command
		return
	}
	c := []rune(k)[0]

	// Counts.
	if c >= '0' && c <= '9' && e.prefix == 0 && (c != '0' || (e.op == 0 && e.count1 != "") || (e.op != 0 && e.count2 != "")) {
		if e.op == 0 {
			e.count1 += k
		} else {
			e.count2 += k
		}
		return
	}

	// Second key of gg / iw.
	if e.prefix != 0 {
		p := e.prefix
		e.prefix = 0
		switch {
		case p == 'g' && c == 'g':
			e.motionKey('G', true)
		case (p == 'i' || p == 'a') && c == 'w':
			e.wordObject(p == 'a')
		case (p == 'i' || p == 'a') && c == 'p':
			e.paraObject(p == 'a')
		default:
			e.resetCmd()
		}
		return
	}
	if c == 'g' || ((c == 'i' || c == 'a') && (e.op != 0 || visual)) {
		e.prefix = c
		return
	}

	if visual {
		e.visualKey(c)
		return
	}

	// Operator pending: a doubled operator (dd, cc, yy, >>, <<) works on
	// lines; anything else must be a motion.
	if e.op != 0 {
		if c == e.op {
			e.lineOp()
			return
		}
		e.motionKey(c, false)
		return
	}

	switch c {
	case 'd', 'c', 'y', '>', '<':
		e.op = c
	case 'x':
		e.op = 'd'
		e.motionKey('l', false)
	case 'D':
		e.op = 'd'
		e.motionKey('$', false)
	case 'C':
		e.op = 'c'
		e.motionKey('$', false)
	case 'p', 'P':
		e.put(c == 'P')
	case 'J':
		e.join()
	case 'u':
		n := e.count()
		e.resetCmd()
		for i := 0; i < n; i++ {
			e.undoOnce()
		}
	case 'i', 'a', 'I', 'A', 'o', 'O':
		e.startInsert(c)
	case 'v':
		n := e.count()
		e.resetCmd()
		e.mode, e.anch = Visual, e.cur
		e.cur.Col = min(e.cur.Col+n-1, max(len(e.line())-1, 0)) // 3v: three characters
		e.setWant()
	case 'V':
		n := e.count()
		e.resetCmd()
		e.mode, e.anch = VisualLine, e.cur
		if r := min(e.cur.Row+n-1, len(e.lines)-1); r != e.cur.Row { // 3V: three lines
			e.cur = Pos{r, e.colFor(r)}
		}
	default:
		e.motionKey(c, false)
	}
}

func (e *Editor) startInsert(c rune) {
	n := e.count()
	e.resetCmd()
	switch c {
	case 'a':
		if len(e.line()) > 0 {
			e.cur.Col++
		}
	case 'I':
		e.cur.Col = firstNonBlank(e.line())
	case 'A':
		e.cur.Col = len(e.line())
	case 'o', 'O':
		e.enterInsert()
		e.openLine(c == 'o')
		e.insCount, e.insKind = n, c
		return
	}
	e.enterInsert()
	e.insCount, e.insKind = n, c
}

// openLine adds a line below (or above) the cursor's, with its indent.
func (e *Editor) openLine(below bool) {
	ind := leadingWhite(e.line())
	row := e.cur.Row
	if below {
		row++
	}
	e.lines = append(e.lines[:row], append([][]rune{append([]rune{}, ind...)}, e.lines[row:]...)...)
	e.cur = Pos{row, len(ind)}
	if len(ind) > 0 {
		e.autoIndent = row
	}
}

func (e *Editor) visualKey(c rune) {
	switch c {
	case 'v', 'V':
		m := Visual
		if c == 'V' {
			m = VisualLine
		}
		e.resetCmd()
		if e.mode == m {
			e.toNormal()
		} else {
			e.mode = m
		}
		return
	case 'o':
		e.anch, e.cur = e.cur, e.anch
		e.resetCmd()
		return
	case 'D', 'X', 'Y', 'C', 'S', 'R':
		// Capitals work on whole lines, as in vim.
		start, end, _, _ := e.Selection()
		e.resetCmd()
		e.mode = Normal
		op := map[rune]rune{'D': 'd', 'X': 'd', 'Y': 'y', 'C': 'c', 'S': 'c', 'R': 'c'}[c]
		cur := e.cur
		e.applyLines(op, start.Row, end.Row)
		if op == 'y' {
			e.lineYankCursor(cur)
		}
		return
	case 'J':
		start, end, _, _ := e.Selection()
		e.resetCmd()
		e.mode = Normal
		e.cur = Pos{start.Row, e.cur.Col}
		e.count1 = strconvItoa(max(end.Row-start.Row+1, 2))
		e.join()
		return
	case 'p', 'P':
		e.replaceSelection(c == 'P')
		return
	case 'I', 'A':
		// Outside block mode vim's visual I types at column 0 of the
		// selection's first line, and A after the cursor.
		start, _, _, _ := e.Selection()
		e.resetCmd()
		e.mode = Normal
		if c == 'I' {
			e.cur = Pos{start.Row, 0}
			e.startInsert('i')
		} else {
			e.startInsert('a')
		}
		return
	case 'd', 'x', 'y', 'c', '>', '<':
		op := c
		if op == 'x' {
			op = 'd'
		}
		start, end, linewise, _ := e.Selection()
		e.shifts = e.count()
		defer func() { e.shifts = 0 }()
		e.resetCmd()
		e.mode = Normal
		if linewise {
			cur := e.cur
			e.applyLines(op, start.Row, end.Row)
			if op == 'y' {
				e.lineYankCursor(cur)
			}
		} else {
			end.Col = min(end.Col+1, len(e.lines[end.Row]))
			if e.want == -1 && end.Row < len(e.lines)-1 {
				// After $ a visual selection includes the line break.
				end = Pos{end.Row + 1, 0}
			}
			if op == '>' || op == '<' {
				e.applyLines(op, start.Row, end.Row)
			} else {
				e.applyRange(op, start, end)
			}
		}
		return
	}
	e.motionKey(c, false)
}

// replaceSelection is p / P in visual mode: the selection is replaced by
// what was yanked. p then holds the replaced text; P keeps the register.
func (e *Editor) replaceSelection(keep bool) {
	reg := e.reg
	start, end, linewise, _ := e.Selection()
	n := e.count()
	e.resetCmd()
	e.mode = Normal
	n0 := len(e.undo)
	before := e.snap()
	if linewise {
		e.applyLines('d', start.Row, end.Row)
	} else {
		end.Col = min(end.Col+1, len(e.lines[end.Row]))
		e.applyRange('d', start, end)
	}
	removed := e.reg
	if reg.text != "" || reg.linewise {
		e.reg = reg
		e.count1 = strconvItoa(n) // 3p puts it three times
		switch {
		case linewise && !reg.linewise:
			// Text into whole lines: it goes in as its own line.
			e.lines = append(e.lines[:start.Row], append([][]rune{{}}, e.lines[start.Row:]...)...)
			e.cur = Pos{start.Row, 0}
			if n > 1 { // each copy on its own line
				e.reg = register{text: strings.TrimSuffix(strings.Repeat(reg.text+"\n", n), "\n")}
				e.count1 = ""
			}
			e.put(true)
			e.reg = reg
			if len(e.lines) > start.Row+1 && len(e.lines[len(e.lines)-1]) == 0 && len(before.lines) == end.Row+1 {
				e.lines = e.lines[:len(e.lines)-1]
			}
		case !linewise && reg.linewise:
			// Lines into part of a line: split it and put them between.
			l := e.lines[start.Row]
			head := append([]rune{}, l[:start.Col]...)
			tail := append([]rune{}, l[start.Col:]...)
			e.lines = append(e.lines[:start.Row], append([][]rune{head, tail}, e.lines[start.Row+1:]...)...)
			e.cur = Pos{start.Row, 0}
			e.put(false)
		default:
			e.cur = start
			if linewise && start.Row >= len(e.lines) {
				e.cur.Row = len(e.lines) - 1
				e.put(false)
			} else {
				e.put(true)
			}
		}
	}
	e.reg = removed
	if keep {
		e.reg = reg
	}
	// One undo step for the whole replacement.
	e.undo = append(e.undo[:n0], before)
	e.redo = nil
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// ---- motions ----

type motion struct {
	to        Pos
	linewise  bool
	inclusive bool
}

// motionKey runs motion key c: it moves the cursor, or, with an operator
// pending, applies the operator up to where the motion goes.
func (e *Editor) motionKey(c rune, gg bool) {
	n, counted := e.count(), e.hasCount()
	op := e.op
	mo, ok := e.motion(c, n, counted, gg, op)
	e.resetCmd()
	if !ok {
		// vim still starts a change when h or backspace can't move.
		if c == 'h' || c == '\b' {
			switch op {
			case 'c':
				e.enterInsert()
			case '>', '<':
				e.applyLines(op, e.cur.Row, e.cur.Row)
			case 'y':
				e.reg = register{} // vim yanks the empty text
			}
		}
		return
	}
	if op == 0 {
		e.cur = mo.to
		if e.mode == Normal {
			e.clampCursor()
		} else {
			e.cur.Col = min(e.cur.Col, max(len(e.lines[e.cur.Row])-1, 0))
		}
		switch c {
		case '$':
			e.want = -1
		case 'j', 'k', 'G':
		default:
			e.setWant()
		}
		return
	}
	if mo.linewise {
		a, b := e.cur.Row, mo.to.Row
		if b < a {
			a, b = b, a
		}
		e.applyLines(op, a, b)
		return
	}
	start, end := e.cur, mo.to
	if end.less(start) {
		start, end = end, start
	}
	if mo.inclusive {
		end.Col = min(end.Col+1, len(e.lines[end.Row]))
	} else if end.Col == 0 && end.Row > start.Row {
		// vim's :h exclusive rule: ending at column 0 stops at the end of
		// the line before, and from at or before the first non-blank it
		// works on whole lines.
		end = Pos{end.Row - 1, len(e.lines[end.Row-1])}
		if start.Col <= firstNonBlank(e.lines[start.Row]) {
			e.applyLines(op, start.Row, end.Row)
			return
		}
	}
	switch {
	case op == '>' || op == '<':
		e.applyLines(op, start.Row, end.Row) // indenting always works on lines
	case start == end:
		if op == 'c' { // changing nothing still starts typing there
			e.cur = start
			e.enterInsert()
		}
	default:
		e.applyRange(op, start, end)
	}
}

func (e *Editor) motion(c rune, n int, counted, gg bool, op rune) (motion, bool) {
	p := e.cur
	switch c {
	case 'h':
		if p.Col == 0 {
			return motion{}, false
		}
		return motion{to: Pos{p.Row, max(p.Col-n, 0)}}, true
	case 'l':
		l := len(e.line())
		if op == 0 && p.Col >= l-1 || l == 0 {
			if op != 0 && l > 0 {
				return motion{to: Pos{p.Row, l}}, true
			}
			return motion{}, false
		}
		return motion{to: Pos{p.Row, min(p.Col+n, l)}}, true
	case 'j', 'k':
		d := n
		if c == 'k' {
			d = -n
		}
		r := p.Row + d
		if r < 0 || r >= len(e.lines) {
			if (c == 'j' && p.Row == len(e.lines)-1) || (c == 'k' && p.Row == 0) {
				return motion{}, false
			}
			r = clampInt(r, 0, len(e.lines)-1)
		}
		return motion{to: Pos{r, e.colFor(r)}, linewise: true}, true
	case '\b': // backspace: back n characters, onto the line above at its start
		to := p
		for i := 0; i < n; i++ {
			switch {
			case to.Col > 0:
				to.Col--
			case to.Row > 0:
				to = Pos{to.Row - 1, len(e.lines[to.Row-1])}
				if op == 0 {
					to.Col = max(to.Col-1, 0)
				}
			}
		}
		if to == p {
			return motion{}, false
		}
		return motion{to: to}, true
	case '+': // enter: down n lines, to the first non-blank
		r := p.Row + n
		if r >= len(e.lines) {
			if p.Row == len(e.lines)-1 {
				return motion{}, false
			}
			r = len(e.lines) - 1
		}
		return motion{to: Pos{r, firstNonBlank(e.lines[r])}, linewise: true}, true
	case '0':
		return motion{to: Pos{p.Row, 0}}, true
	case '^':
		return motion{to: Pos{p.Row, firstNonBlank(e.line())}}, true
	case '$':
		if n > 1 && p.Row == len(e.lines)-1 {
			return motion{}, false // like vim: 3$ (3D, 3C) on the last line fails
		}
		r := min(p.Row+n-1, len(e.lines)-1)
		return motion{to: Pos{r, max(len(e.lines[r])-1, 0)}, inclusive: true}, true
	case 'G':
		r := len(e.lines) - 1
		if gg {
			r = 0
		}
		if counted {
			r = clampInt(n-1, 0, len(e.lines)-1)
		}
		return motion{to: Pos{r, e.colFor(r)}, linewise: true}, true
	case 'w':
		if op == 'c' && !e.isBlankAt(p) {
			// cw changes to the end of the word, like ce.
			to := p
			for i := 0; i < n; i++ {
				to = e.wordEnd(to, i == 0)
			}
			return motion{to: to, inclusive: true}, true
		}
		to := p
		for i := 0; i < n; i++ {
			prev := to
			next, atEnd := e.wordFwd(to)
			if op != 0 && i == n-1 && (next.Row > prev.Row || atEnd) {
				// vim: with an operator, a w that runs off the end of a
				// line stops at the end of that line.
				row := prev.Row
				if next.Row > prev.Row {
					row = next.Row - 1
					for row > prev.Row && len(e.lines[row]) == 0 {
						row--
					}
				}
				if end := (Pos{row, len(e.lines[row])}); end != p || next.Row == prev.Row {
					return motion{to: end}, true
				}
				// From an empty line: go on to the next line, and the
				// column-0 rule makes it take the empty line.
			}
			to = next
		}
		return motion{to: to}, true
	case 'e':
		to := p
		for i := 0; i < n; i++ {
			to = e.wordEnd(to, false)
		}
		return motion{to: to, inclusive: true}, true
	case 'b':
		if p == (Pos{}) {
			return motion{}, false
		}
		to := p
		for i := 0; i < n; i++ {
			to = e.wordBack(to)
		}
		return motion{to: to}, true
	}
	return motion{}, false
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

// Character classes for word motions, as in vim: blanks, punctuation,
// and word characters (letters, digits, _).
func class(r rune) int {
	switch {
	case r == ' ' || r == '\t':
		return 0
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return 2
	}
	return 1
}

func (e *Editor) isBlankAt(p Pos) bool {
	l := e.lines[p.Row]
	return p.Col >= len(l) || class(l[p.Col]) == 0
}

// wordFwd is w: the start of the next word. atEnd reports that there is
// no next word (the cursor went to the end of the text).
func (e *Editor) wordFwd(p Pos) (Pos, bool) {
	l := e.lines[p.Row]
	if p.Col < len(l) {
		if c := class(l[p.Col]); c != 0 {
			for p.Col < len(l) && class(l[p.Col]) == c {
				p.Col++
			}
		}
	}
	for {
		l = e.lines[p.Row]
		if p.Col >= len(l) {
			if p.Row == len(e.lines)-1 {
				return Pos{p.Row, len(l)}, true
			}
			p = Pos{p.Row + 1, 0}
			if len(e.lines[p.Row]) == 0 {
				return p, false // an empty line counts as a word
			}
			continue
		}
		if class(l[p.Col]) == 0 {
			p.Col++
			continue
		}
		return p, false
	}
}

// wordEnd is e: the end of this or the next word. first is for cw, which
// stays in the current word when already on its last character.
func (e *Editor) wordEnd(p Pos, stayIfInWord bool) Pos {
	if stayIfInWord {
		l := e.lines[p.Row]
		c := class(l[p.Col])
		for p.Col+1 < len(l) && class(l[p.Col+1]) == c {
			p.Col++
		}
		return p
	}
	next := func(p Pos) (Pos, bool) {
		if p.Col+1 < len(e.lines[p.Row]) {
			return Pos{p.Row, p.Col + 1}, true
		}
		if p.Row+1 < len(e.lines) {
			return Pos{p.Row + 1, 0}, true
		}
		return p, false
	}
	q, ok := next(p)
	if !ok {
		return p
	}
	p = q
	for {
		l := e.lines[p.Row]
		if len(l) == 0 || class(l[p.Col]) == 0 {
			q, ok := next(p)
			if !ok {
				return Pos{p.Row, max(len(l)-1, 0)}
			}
			p = q
			continue
		}
		break
	}
	l := e.lines[p.Row]
	c := class(l[p.Col])
	for p.Col+1 < len(l) && class(l[p.Col+1]) == c {
		p.Col++
	}
	return p
}

// wordBack is b: the start of this or the previous word.
func (e *Editor) wordBack(p Pos) Pos {
	prev := func(p Pos) (Pos, bool) {
		if p.Col > 0 {
			return Pos{p.Row, p.Col - 1}, true
		}
		if p.Row > 0 {
			return Pos{p.Row - 1, max(len(e.lines[p.Row-1])-1, 0)}, true
		}
		return p, false
	}
	q, ok := prev(p)
	if !ok {
		return p
	}
	p = q
	for {
		l := e.lines[p.Row]
		if len(l) == 0 {
			return p
		}
		if p.Col >= len(l) {
			p.Col = len(l) - 1
		}
		if class(l[p.Col]) != 0 {
			break
		}
		q, ok := prev(p)
		if !ok {
			return p
		}
		if q.Row != p.Row && len(e.lines[q.Row]) == 0 {
			return q
		}
		p = q
	}
	l := e.lines[p.Row]
	c := class(l[p.Col])
	for p.Col > 0 && class(l[p.Col-1]) == c {
		p.Col--
	}
	return p
}

// wordObject is iw / aw after an operator or in visual mode. iw is the run
// of word (or blank) characters under the cursor; aw adds the blanks after
// it, or before it when there are none after.
// characters, punctuation or blanks under the cursor.
func (e *Editor) wordObject(around bool) {
	op := e.op
	l := e.line()
	e.resetCmd()
	if len(l) == 0 {
		return
	}
	col := min(e.cur.Col, len(l)-1)
	c := class(l[col])
	a, b := col, col
	for a > 0 && class(l[a-1]) == c {
		a--
	}
	for b+1 < len(l) && class(l[b+1]) == c {
		b++
	}
	if around {
		white := func(i int) bool { return l[i] == ' ' || l[i] == '\t' }
		if white(col) {
			// blanks, then the word after them
			if b+1 < len(l) {
				c2 := class(l[b+1])
				for b+1 < len(l) && class(l[b+1]) == c2 {
					b++
				}
			}
		} else if b+1 < len(l) && white(b+1) {
			for b+1 < len(l) && white(b+1) {
				b++
			}
		} else {
			for a > 0 && white(a-1) {
				a--
			}
		}
	}
	if e.mode == Visual || e.mode == VisualLine {
		e.mode = Visual
		e.anch, e.cur = Pos{e.cur.Row, a}, Pos{e.cur.Row, b}
		return
	}
	if op != 0 {
		e.applyRange(op, Pos{e.cur.Row, a}, Pos{e.cur.Row, b + 1})
	}
}

// paraObject is ip / ap: the lines around the cursor that are all blank
// or all not blank; ap adds the blank lines after (or else before) them.
func (e *Editor) paraObject(around bool) {
	op := e.op
	e.resetCmd()
	blank := func(r int) bool { return len(strings.TrimSpace(string(e.lines[r]))) == 0 }
	run := func(a, b int) (int, int) {
		k := blank(a)
		for a > 0 && blank(a-1) == k {
			a--
		}
		for b+1 < len(e.lines) && blank(b+1) == k {
			b++
		}
		return a, b
	}
	a, b := run(e.cur.Row, e.cur.Row)
	if around {
		if b+1 < len(e.lines) {
			_, b = run(b+1, b+1)
		} else if a > 0 && !blank(a) {
			a, _ = run(a-1, a-1)
		}
	}
	if e.mode == Visual || e.mode == VisualLine {
		e.mode = VisualLine
		e.anch, e.cur = Pos{a, 0}, Pos{b, e.colFor(b)}
		return
	}
	if op != 0 {
		e.applyLines(op, a, b)
	}
}

// ---- operators ----

// applyRange applies op to the characters from start up to (not
// including) end.
func (e *Editor) applyRange(op rune, start, end Pos) {
	text := e.textRange(start, end)
	switch op {
	case 'y':
		e.reg = register{text: text}
		e.yanked(text)
		e.cur = start
		e.clampCursor()
	case 'd', 'c':
		e.saveUndo()
		e.reg = register{text: text}
		head := e.lines[start.Row][:start.Col]
		tail := e.lines[end.Row][end.Col:]
		nl := append(append([]rune{}, head...), tail...)
		e.lines = append(e.lines[:start.Row], append([][]rune{nl}, e.lines[end.Row+1:]...)...)
		e.cur = start
		if op == 'c' {
			e.insStart = &e.undo[len(e.undo)-1]
			e.undo = e.undo[:len(e.undo)-1]
			e.mode = Insert
			return
		}
		e.clampCursor()
	case '>', '<':
		e.applyLines(op, start.Row, end.Row)
		return
	}
	e.setWant()
}

// lineOp is a doubled operator (dd, 3yy …) on count lines from the cursor.
func (e *Editor) lineOp() {
	n := e.count()
	op := e.op
	e.resetCmd()
	a := e.cur.Row
	if n > 1 && a == len(e.lines)-1 {
		return // like vim: 3dd on the last line can't go down, so does nothing
	}
	b := min(a+n-1, len(e.lines)-1)
	e.applyLines(op, a, b)
}

// applyLines applies op to whole lines a..b.
func (e *Editor) applyLines(op rune, a, b int) {
	var parts []string
	for _, l := range e.lines[a : b+1] {
		parts = append(parts, string(l))
	}
	text := strings.Join(parts, "\n")
	switch op {
	case 'y':
		e.reg = register{text: text, linewise: true}
		e.yanked(text + "\n")
		if e.cur.Row > a || (e.mode != Normal) {
			e.cur.Row = a
		}
		e.cur.Row = min(e.cur.Row, a)
		e.clampCursor()
	case 'd':
		e.saveUndo()
		e.reg = register{text: text, linewise: true}
		e.lines = append(e.lines[:a], e.lines[b+1:]...)
		if len(e.lines) == 0 {
			e.lines = [][]rune{{}}
		}
		r := min(a, len(e.lines)-1)
		e.cur = Pos{r, e.colFor(r)}
	case 'c':
		e.saveUndo()
		e.reg = register{text: text, linewise: true}
		ind := leadingWhite(e.lines[a])
		e.lines = append(e.lines[:a], append([][]rune{append([]rune{}, ind...)}, e.lines[b+1:]...)...)
		e.cur = Pos{a, len(ind)}
		e.insStart = &e.undo[len(e.undo)-1]
		e.undo = e.undo[:len(e.undo)-1]
		e.mode = Insert
		return
	case '>', '<':
		e.saveUndo()
		for i := 0; i < max(e.shifts, 1); i++ {
			for r := a; r <= b; r++ {
				l := e.lines[r]
				if op == '>' {
					if len(l) > 0 {
						e.lines[r] = append([]rune{'\t'}, l...)
					}
					continue
				}
				e.lines[r] = unindent(l)
			}
		}
		e.cur = Pos{a, e.colFor(a)}
	}
	e.setWant()
}

// unindent removes one level of indent (a tab, or up to 8 spaces).
func unindent(l []rune) []rune {
	if len(l) > 0 && l[0] == '\t' {
		return append([]rune{}, l[1:]...)
	}
	i := 0
	for i < len(l) && i < 8 && l[i] == ' ' {
		i++
	}
	if i < len(l) && l[i] == '\t' && i < 8 {
		i++
	}
	return append([]rune{}, l[i:]...)
}

func (e *Editor) yanked(text string) {
	if e.OnYank != nil {
		e.OnYank(text)
	}
}

func (e *Editor) textRange(start, end Pos) string {
	if start.Row == end.Row {
		return string(e.lines[start.Row][start.Col:end.Col])
	}
	var b strings.Builder
	b.WriteString(string(e.lines[start.Row][start.Col:]))
	for r := start.Row + 1; r < end.Row; r++ {
		b.WriteString("\n" + string(e.lines[r]))
	}
	b.WriteString("\n" + string(e.lines[end.Row][:end.Col]))
	return b.String()
}

// put is p (after the cursor) or P (before).
func (e *Editor) put(before bool) {
	n := e.count()
	e.resetCmd()
	if e.reg.text == "" && !e.reg.linewise {
		return
	}
	e.saveUndo()
	if e.reg.linewise {
		var add [][]rune
		for i := 0; i < n; i++ {
			for _, l := range strings.Split(e.reg.text, "\n") {
				add = append(add, []rune(l))
			}
		}
		row := e.cur.Row + 1
		if before {
			row = e.cur.Row
		}
		e.lines = append(e.lines[:row], append(add, e.lines[row:]...)...)
		e.cur = Pos{row, firstNonBlank(e.lines[row])}
		e.setWant()
		return
	}
	text := strings.Repeat(e.reg.text, n)
	col := e.cur.Col
	if !before && len(e.line()) > 0 {
		col++
	}
	l := e.line()
	head, tail := string(l[:col]), string(l[col:])
	parts := strings.Split(head+text+tail, "\n")
	nl := make([][]rune, len(parts))
	for i, p := range parts {
		nl[i] = []rune(p)
	}
	e.lines = append(e.lines[:e.cur.Row], append(nl, e.lines[e.cur.Row+1:]...)...)
	if strings.Contains(text, "\n") {
		e.cur = Pos{e.cur.Row, col}
	} else {
		e.cur = Pos{e.cur.Row, col + len([]rune(text)) - 1}
	}
	e.clampCursor()
	e.setWant()
}

// join is J: join count lines (at least two), like vim.
func (e *Editor) join() {
	n := max(e.count(), 2)
	e.resetCmd()
	if e.cur.Row >= len(e.lines)-1 {
		return
	}
	e.saveUndo()
	for i := 1; i < n && e.cur.Row < len(e.lines)-1; i++ {
		cur := e.lines[e.cur.Row]
		next := e.lines[e.cur.Row+1]
		k := 0
		for k < len(next) && class(next[k]) == 0 {
			k++
		}
		next = next[k:]
		endsBlank := len(cur) > 0 && (cur[len(cur)-1] == ' ' || cur[len(cur)-1] == '\t')
		sep := []rune{' '}
		if len(next) == 0 || next[0] == ')' || endsBlank || len(cur) == 0 {
			sep = nil
		}
		col := len(cur) // the joining space, or where the next line starts
		if len(next) == 0 {
			col = max(len(cur)-1, 0)
		}
		joined := append(append(append([]rune{}, cur...), sep...), next...)
		e.lines[e.cur.Row] = joined
		e.lines = append(e.lines[:e.cur.Row+1], e.lines[e.cur.Row+2:]...)
		e.cur.Col = col
	}
	e.clampCursor()
	e.setWant()
}

// ---- undo ----

func (e *Editor) snap() snapshot {
	cp := make([][]rune, len(e.lines))
	for i, l := range e.lines {
		cp[i] = append([]rune{}, l...)
	}
	return snapshot{lines: cp, cur: e.cur}
}

func (e *Editor) saveUndo() { e.pushUndo(e.snap()) }

func (e *Editor) pushUndo(s snapshot) {
	e.undo = append(e.undo, s)
	if len(e.undo) > 500 {
		e.undo = e.undo[1:]
	}
	e.redo = nil
}

func (e *Editor) undoOnce() {
	if len(e.undo) == 0 {
		return
	}
	s := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	e.redo = append(e.redo, e.snap())
	e.restore(s)
}

func (e *Editor) redoOnce() {
	if len(e.redo) == 0 {
		return
	}
	s := e.redo[len(e.redo)-1]
	e.redo = e.redo[:len(e.redo)-1]
	e.undo = append(e.undo, e.snap())
	e.restore(s)
}

func (e *Editor) restore(s snapshot) {
	e.lines = s.lines
	e.cur = s.cur
	e.clampCursor()
	e.setWant()
}

func sameLines(a, b [][]rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if string(a[i]) != string(b[i]) {
			return false
		}
	}
	return true
}

// ---- helpers ----

func (e *Editor) line() []rune { return e.lines[e.cur.Row] }

// colFor is the column line moves land on in row r: the one you were
// aiming for (vim's curswant), kept inside the line; nvim's default
// 'nostartofline' keeps it for gg, G, dd and >> too.
func (e *Editor) colFor(r int) int {
	l := e.lines[r]
	if e.want < 0 {
		return max(len(l)-1, 0)
	}
	return min(colAt(l, e.want), max(len(l)-1, 0))
}

// setWant remembers the cursor's screen column for j and k.
func (e *Editor) setWant() { e.want = screenCol(e.line(), e.cur.Col) }

const tabStop = 8 // nvim's default

func runeCells(r rune, at int) int {
	if r == '\t' {
		return tabStop - at%tabStop
	}
	return max(runewidth.RuneWidth(r), 1)
}

// screenCol is the screen column where character col of l starts.
func screenCol(l []rune, col int) int {
	v := 0
	for i := 0; i < col && i < len(l); i++ {
		v += runeCells(l[i], v)
	}
	return v
}

// colAt is the character of l covering screen column v (len(l) past it).
func colAt(l []rune, v int) int {
	at := 0
	for i, r := range l {
		w := runeCells(r, at)
		if at+w > v {
			return i
		}
		at += w
	}
	return len(l)
}

// clampCursor keeps the cursor inside the text: on a character in normal
// mode, up to just past the end in insert mode.
func (e *Editor) clampCursor() {
	if len(e.lines) == 0 {
		e.lines = [][]rune{{}}
	}
	e.cur.Row = clampInt(e.cur.Row, 0, len(e.lines)-1)
	limit := len(e.lines[e.cur.Row])
	if e.mode != Insert {
		limit = max(limit-1, 0)
	}
	e.cur.Col = clampInt(e.cur.Col, 0, limit)
}

func leadingWhite(l []rune) []rune {
	i := 0
	for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	return append([]rune{}, l[:i]...)
}

func firstNonBlank(l []rune) int {
	i := 0
	for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	if i == len(l) {
		return max(len(l)-1, 0)
	}
	return i
}

// lineYankCursor places the cursor after a line-visual yank as vim does:
// it stays put when it was on the first line above the anchor, else it goes
// to column 0 of the first line.
func (e *Editor) lineYankCursor(cur Pos) {
	if cur.Row < e.anch.Row {
		e.cur = cur
		return
	}
	e.cur = Pos{e.anch.Row, 0}
}
