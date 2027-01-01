package vimedit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A case is a start text, a cursor (row, col in characters) and the keys
// pressed. TestAgainstNvim runs each in real nvim and in Editor and
// compares the text and cursor, so the editor is checked against nvim
// itself rather than against what we think vim does.
type tcase struct {
	name     string
	text     string
	at       Pos
	keys     []string
	textOnly bool   // compare only the text (e.g. the cursor after undo)
	reg      string // start with this yanked (charwise)
}

func k(s string) []string { // "dw" → ["d","w"]; <esc> style names in angle brackets
	var out []string
	for i := 0; i < len(s); {
		if s[i] == '<' {
			if j := strings.IndexByte(s[i:], '>'); j > 1 {
				out = append(out, s[i+1:i+j])
				i += j + 1
				continue
			}
		}
		r := []rune(s[i:])[0]
		out = append(out, string(r))
		i += len(string(r))
	}
	return out
}

var cases = []tcase{
	// moves
	{name: "h l", text: "hello world", at: Pos{0, 4}, keys: k("hhl")},
	{name: "l at end", text: "abc", at: Pos{0, 2}, keys: k("l")},
	{name: "j k keep column", text: "long line here\nab\nanother long", at: Pos{0, 8}, keys: k("jj")},
	{name: "j then k back", text: "long line here\nab\nanother long", at: Pos{0, 8}, keys: k("jjkk")},
	{name: "$ then j", text: "short\nmuch longer line", at: Pos{0, 1}, keys: k("$j")},
	{name: "count j", text: "a\nb\nc\nd\ne", at: Pos{0, 0}, keys: k("3j")},
	{name: "j past end", text: "a\nb", at: Pos{0, 0}, keys: k("5j")},
	{name: "w", text: "foo bar baz", at: Pos{0, 0}, keys: k("w")},
	{name: "w punctuation", text: "foo.bar(baz) qux", at: Pos{0, 0}, keys: k("www")},
	{name: "w across lines", text: "foo\n  bar", at: Pos{0, 0}, keys: k("w")},
	{name: "w empty line", text: "foo\n\nbar", at: Pos{0, 0}, keys: k("w")},
	{name: "w at end", text: "foo bar", at: Pos{0, 4}, keys: k("w")},
	{name: "3w", text: "a b c d e", at: Pos{0, 0}, keys: k("3w")},
	{name: "b", text: "foo bar baz", at: Pos{0, 9}, keys: k("b")},
	{name: "b across lines", text: "foo bar\n  baz", at: Pos{1, 2}, keys: k("bb")},
	{name: "b empty line", text: "foo\n\nbar", at: Pos{2, 0}, keys: k("b")},
	{name: "b punctuation", text: "foo.bar(baz)", at: Pos{0, 11}, keys: k("bbb")},
	{name: "e", text: "foo bar baz", at: Pos{0, 0}, keys: k("e")},
	{name: "e twice", text: "foo bar baz", at: Pos{0, 0}, keys: k("ee")},
	{name: "e across lines", text: "foo\n  bar", at: Pos{0, 2}, keys: k("e")},
	{name: "0 ^ $", text: "   indented text", at: Pos{0, 8}, keys: k("0")},
	{name: "^", text: "   indented text", at: Pos{0, 8}, keys: k("^")},
	{name: "$", text: "   indented text", at: Pos{0, 4}, keys: k("$")},
	{name: "gg", text: "one\n  two\nthree", at: Pos{2, 3}, keys: k("gg")},
	{name: "G", text: "one\n  two\n  three", at: Pos{0, 1}, keys: k("G")},
	{name: "2G", text: "one\n  two\nthree", at: Pos{0, 0}, keys: k("2G")},
	{name: "wide chars", text: "héllo wörld 世界 ok", at: Pos{0, 0}, keys: k("www")},

	// delete
	{name: "x", text: "hello", at: Pos{0, 1}, keys: k("x")},
	{name: "3x", text: "hello", at: Pos{0, 1}, keys: k("3x")},
	{name: "x at end", text: "hello", at: Pos{0, 4}, keys: k("x")},
	{name: "x past end count", text: "hello", at: Pos{0, 3}, keys: k("9x")},
	{name: "dw", text: "foo bar baz", at: Pos{0, 0}, keys: k("dw")},
	{name: "dw last word", text: "foo bar\nnext", at: Pos{0, 4}, keys: k("dw")},
	{name: "dw end of text", text: "foo bar", at: Pos{0, 4}, keys: k("dw")},
	{name: "2dw", text: "a b c d", at: Pos{0, 0}, keys: k("2dw")},
	{name: "d2w", text: "a b c d", at: Pos{0, 0}, keys: k("d2w")},
	{name: "de", text: "foo bar baz", at: Pos{0, 0}, keys: k("de")},
	{name: "db", text: "foo bar baz", at: Pos{0, 8}, keys: k("db")},
	{name: "d$", text: "foo bar baz", at: Pos{0, 4}, keys: k("d$")},
	{name: "D", text: "foo bar baz", at: Pos{0, 4}, keys: k("D")},
	{name: "d0", text: "foo bar baz", at: Pos{0, 4}, keys: k("d0")},
	{name: "dd", text: "one\ntwo\nthree", at: Pos{1, 1}, keys: k("dd")},
	{name: "dd last line", text: "one\ntwo\n  three", at: Pos{2, 3}, keys: k("dd")},
	{name: "dd only line", text: "only", at: Pos{0, 1}, keys: k("dd")},
	{name: "2dd", text: "one\ntwo\nthree\nfour", at: Pos{1, 0}, keys: k("2dd")},
	{name: "dj", text: "one\ntwo\nthree\nfour", at: Pos{1, 0}, keys: k("dj")},
	{name: "dk", text: "one\ntwo\nthree\nfour", at: Pos{2, 0}, keys: k("dk")},
	{name: "dG", text: "one\ntwo\nthree", at: Pos{1, 0}, keys: k("dG")},
	{name: "dgg", text: "one\ntwo\nthree", at: Pos{1, 0}, keys: k("dgg")},
	{name: "diw", text: "foo bar baz", at: Pos{0, 5}, keys: k("diw")},
	{name: "diw on blank", text: "foo   bar", at: Pos{0, 4}, keys: k("diw")},
	{name: "dh", text: "hello", at: Pos{0, 3}, keys: k("dh")},
	{name: "dl", text: "hello", at: Pos{0, 3}, keys: k("dl")},
	{name: "d esc cancels", text: "hello", at: Pos{0, 1}, keys: k("d<esc>x")},

	// change
	{name: "cw", text: "foo bar baz", at: Pos{0, 0}, keys: k("cwXY<esc>")},
	{name: "cw on blank", text: "foo   bar", at: Pos{0, 3}, keys: k("cwX<esc>")},
	{name: "cw last char", text: "foo bar", at: Pos{0, 2}, keys: k("cwX<esc>")},
	{name: "2cw", text: "a b c d", at: Pos{0, 0}, keys: k("2cwX<esc>")},
	{name: "ce", text: "foo bar baz", at: Pos{0, 4}, keys: k("ceX<esc>")},
	{name: "cb", text: "foo bar baz", at: Pos{0, 8}, keys: k("cbX<esc>")},
	{name: "c$", text: "foo bar baz", at: Pos{0, 4}, keys: k("c$X<esc>")},
	{name: "C", text: "foo bar baz", at: Pos{0, 4}, keys: k("CX<esc>")},
	{name: "cc", text: "one\n  two\nthree", at: Pos{1, 3}, keys: k("ccX<esc>")},
	{name: "ciw", text: "foo bar baz", at: Pos{0, 5}, keys: k("ciwX<esc>")},

	// yank and put
	{name: "yw p", text: "foo bar", at: Pos{0, 0}, keys: k("ywP")},
	{name: "yw $p", text: "foo bar", at: Pos{0, 0}, keys: k("yw$p")},
	{name: "yy p", text: "one\ntwo", at: Pos{0, 1}, keys: k("yyp")},
	{name: "yy P", text: "one\ntwo", at: Pos{1, 1}, keys: k("yyP")},
	{name: "2yy p", text: "one\ntwo\nthree", at: Pos{0, 0}, keys: k("2yyGp")},
	{name: "dd p", text: "one\ntwo\nthree", at: Pos{0, 0}, keys: k("ddp")},
	{name: "x p swaps", text: "ab", at: Pos{0, 0}, keys: k("xp")},
	{name: "3p", text: "ab", at: Pos{0, 0}, keys: k("yl3p")},
	{name: "y$ cursor stays", text: "foo bar", at: Pos{0, 4}, keys: k("y$")},
	{name: "yb moves back", text: "foo bar", at: Pos{0, 4}, keys: k("yb")},
	{name: "multi-line charwise p", text: "foo\nbar\nbaz", at: Pos{0, 1}, keys: k("vjyGp")},

	// join and indent
	{name: "J", text: "one\n   two", at: Pos{0, 0}, keys: k("J")},
	{name: "3J", text: "a\nb\nc\nd", at: Pos{0, 0}, keys: k("3J")},
	{name: "J empty next", text: "a\n\nb", at: Pos{0, 0}, keys: k("J")},
	{name: "J trailing space", text: "a  \nb", at: Pos{0, 0}, keys: k("J")},
	{name: "J last line", text: "a\nb", at: Pos{1, 0}, keys: k("J")},
	{name: ">>", text: "one\ntwo", at: Pos{0, 0}, keys: k(">>")},
	{name: "<<", text: "\t\tone\ntwo", at: Pos{0, 0}, keys: k("<<")},
	{name: ">j", text: "one\ntwo\nthree", at: Pos{0, 0}, keys: k(">j")},

	// insert
	{name: "i", text: "world", at: Pos{0, 0}, keys: k("ihello <esc>")},
	{name: "a", text: "ac", at: Pos{0, 0}, keys: k("ab<esc>")},
	{name: "A", text: "foo", at: Pos{0, 0}, keys: k("A bar<esc>")},
	{name: "I", text: "   foo", at: Pos{0, 4}, keys: k("Ibar <esc>")},
	{name: "o", text: "one\ntwo", at: Pos{0, 0}, keys: k("onew<esc>")},
	{name: "O", text: "one\ntwo", at: Pos{1, 0}, keys: k("Onew<esc>")},
	{name: "o keeps indent", text: "  one", at: Pos{0, 0}, keys: k("onew<esc>")},
	{name: "o indent dropped when empty", text: "  one", at: Pos{0, 0}, keys: k("o<esc>")},
	{name: "enter splits", text: "foobar", at: Pos{0, 2}, keys: k("a<enter><esc>")},
	{name: "enter indent", text: "  foobar", at: Pos{0, 4}, keys: k("a<enter>x<esc>")},
	{name: "backspace", text: "abc", at: Pos{0, 2}, keys: k("a<backspace><backspace><esc>")},
	{name: "backspace joins", text: "ab\ncd", at: Pos{1, 0}, keys: k("i<backspace><esc>")},
	{name: "ctrl+w word", text: "x", at: Pos{0, 0}, keys: k("A foo bar<ctrl+w><esc>")},
	{name: "ctrl+w blanks then word", text: "x", at: Pos{0, 0}, keys: k("A foo bar   <ctrl+w><esc>")},
	{name: "ctrl+w punctuation", text: "x", at: Pos{0, 0}, keys: k("A foo.bar()<ctrl+w><esc>")},
	{name: "ctrl+w twice", text: "x", at: Pos{0, 0}, keys: k("A one two three<ctrl+w><ctrl+w><esc>")},
	{name: "ctrl+w mid line", text: "x", at: Pos{0, 0}, keys: k("A alpha beta<left><left><ctrl+w><esc>")},
	{name: "ctrl+u stops at insert start", text: "x", at: Pos{0, 0}, keys: k("A one two<ctrl+u><esc>")},
	{name: "ctrl+u twice", text: "x", at: Pos{0, 0}, keys: k("A one two<ctrl+u><ctrl+u><esc>")},
	{name: "ctrl+u nothing typed", text: "foo bar", at: Pos{0, 0}, keys: k("A<ctrl+u><esc>")},
	{name: "ctrl+w crosses insert start", text: "foo", at: Pos{0, 0}, keys: k("A bar<ctrl+w><ctrl+w><ctrl+w><esc>")},
	{name: "ctrl+w at line start joins", text: "ab\ncd", at: Pos{1, 0}, keys: k("i<ctrl+w><esc>")},
	{name: "ctrl+w after arrow", text: "x", at: Pos{0, 0}, keys: k("A one two<left><ctrl+w><ctrl+w><esc>")},
	{name: "esc moves left", text: "abc", at: Pos{0, 0}, keys: k("A<esc>")},

	// visual
	{name: "v d", text: "hello world", at: Pos{0, 2}, keys: k("vlld")},
	{name: "v w y P", text: "foo bar baz", at: Pos{0, 0}, keys: k("vey$p")},
	{name: "v j d", text: "one\ntwo\nthree", at: Pos{0, 1}, keys: k("vjd")},
	{name: "V d", text: "one\ntwo\nthree", at: Pos{1, 1}, keys: k("Vd")},
	{name: "V j d", text: "one\ntwo\nthree\nfour", at: Pos{1, 1}, keys: k("Vjd")},
	{name: "V y p", text: "one\ntwo", at: Pos{0, 0}, keys: k("Vyp")},
	{name: "v c", text: "hello world", at: Pos{0, 0}, keys: k("vecbye<esc>")},
	{name: "V >", text: "one\ntwo", at: Pos{0, 0}, keys: k("Vj>")},
	{name: "v backwards", text: "hello world", at: Pos{0, 6}, keys: k("vbd")},
	{name: "v iw", text: "foo bar baz", at: Pos{0, 5}, keys: k("viwd")},
	{name: "v x", text: "hello", at: Pos{0, 0}, keys: k("vlx")},
	{name: "v esc", text: "hello", at: Pos{0, 0}, keys: k("vll<esc>x")},

	// edge cases
	{name: "x on empty line", text: "a\n\nb", at: Pos{1, 0}, keys: k("x")},
	{name: "dd on empty line", text: "a\n\nb", at: Pos{1, 0}, keys: k("dd")},
	{name: "d$ on empty line", text: "a\n\nb", at: Pos{1, 0}, keys: k("d$")},
	{name: "5dd past end", text: "a\nb\nc", at: Pos{1, 0}, keys: k("5dd")},
	{name: "p with nothing yanked", text: "abc", at: Pos{0, 1}, keys: k("p")},
	{name: "w trailing blanks", text: "foo   \nbar", at: Pos{0, 0}, keys: k("w")},
	{name: "e one-letter words", text: "a b c", at: Pos{0, 0}, keys: k("ee")},
	{name: "b at start", text: "abc", at: Pos{0, 0}, keys: k("b")},
	{name: "ciw punctuation", text: "foo(bar)", at: Pos{0, 3}, keys: k("ciw[<esc>")},
	{name: "daw middle", text: "foo bar baz", at: Pos{0, 5}, keys: k("daw")},
	{name: "daw last word", text: "foo bar baz", at: Pos{0, 9}, keys: k("daw")},
	{name: "daw on blank", text: "foo   bar baz", at: Pos{0, 4}, keys: k("daw")},
	{name: "caw", text: "foo bar baz", at: Pos{0, 1}, keys: k("cawX<esc>")},
	{name: "v aw", text: "foo bar baz", at: Pos{0, 5}, keys: k("vawd")},
	{name: "yaw p", text: "foo bar baz", at: Pos{0, 5}, keys: k("yaw$p")},
	{name: "3ix", text: "ab", at: Pos{0, 1}, keys: k("3ixy<esc>")},
	{name: "2A", text: "ab", at: Pos{0, 0}, keys: k("2A-<esc>")},
	{name: "2o", text: "  ab", at: Pos{0, 0}, keys: k("2ohi<esc>")},
	{name: "3O", text: "ab", at: Pos{0, 0}, keys: k("3Ox<enter>y<esc>")},
	{name: "Vy cursor", text: "foo\n  bar", at: Pos{1, 3}, keys: k("Vky")},
	{name: "> failed h", text: "abc", at: Pos{0, 0}, keys: k(">h")},
	{name: "3$ last line", text: "abc", at: Pos{0, 0}, keys: k("3Dx")},
	{name: "2C last line", text: "abc\ndef", at: Pos{1, 0}, keys: k("2Cj")},
	{name: "2D", text: "abc\ndef\nghi", at: Pos{0, 1}, keys: k("2D")},
	{name: "vI", text: "  abcd\nefgh", at: Pos{0, 3}, keys: k("vjIX<esc>")},
	{name: "vA", text: "abcd\nefgh", at: Pos{0, 1}, keys: k("vjAX<esc>")},
	{name: "VA", text: "abcd\nefgh", at: Pos{0, 1}, keys: k("VlAX<esc>")},
	{name: "3vd", text: "abcd\nefgh", at: Pos{0, 1}, keys: k("3vd")},
	{name: "2Vd", text: "abcd\nefgh\n\nijkl", at: Pos{2, 0}, keys: k("2Vd")},
	{name: "V2>", text: "x\ny", at: Pos{0, 0}, keys: k("Vj2>")},
	{name: "dip", text: "abcd\nefgh\n\nijkl", at: Pos{1, 0}, keys: k("dip")},
	{name: "dap", text: "abcd\nefgh\n\nijkl", at: Pos{1, 0}, keys: k("dap")},
	{name: "dap last", text: "abcd\n\n\nijkl\nmn", at: Pos{3, 0}, keys: k("dap")},
	{name: "dip blank", text: "abcd\n\n\nijkl", at: Pos{1, 0}, keys: k("dip")},
	{name: "yipP", text: "abcd\nefgh\n\nijkl", at: Pos{0, 2}, keys: k("yipP")},
	{name: "vipd", text: "abcd\nefgh\n\nijkl", at: Pos{3, 0}, keys: k("vipd")},
	{name: "enter drops blanks after cursor", text: "  ab   cd", at: Pos{0, 4}, keys: k("i<enter><esc>")},
	{name: "dw on empty line", text: "ab\n\ncd", at: Pos{1, 0}, keys: k("dw")},
	{name: "db to col 0", text: "foo\nbar", at: Pos{1, 0}, keys: k("db")},
	{name: "cb to end of line", text: "foo {\n\tbar", at: Pos{1, 0}, keys: k("jcbX<esc>")},
	{name: ">b shifts one line", text: "foo\nbar", at: Pos{1, 0}, keys: k(">b")},
	{name: "d} paragraph", text: "  ab\n  cd\n\nef", at: Pos{0, 2}, keys: k("dj")},
	{name: "dl past end", text: "ab\ncd", at: Pos{0, 1}, keys: k("3dl")},
	{name: "failed yh empties register", text: "abc", at: Pos{0, 0}, reg: "R", keys: k("yhp")},
	{name: "failed dh empties register", text: "abc", at: Pos{0, 0}, reg: "R", keys: k("dhp")},
	{name: "visual p", text: "abc def", at: Pos{0, 0}, reg: "R", keys: k("vlp")},
	{name: "visual 3p", text: "abc def", at: Pos{0, 0}, reg: "R", keys: k("vl3p")},
	{name: "V 2P", text: "x\ny", at: Pos{0, 0}, reg: "R", keys: k("V2P")},
	{name: "count insert with left", text: "abcd", at: Pos{0, 0}, keys: k("3ia<left>b<esc>")},
	{name: "count insert right at end", text: "ab", at: Pos{0, 1}, keys: k("3Ax<right>y<esc>")},
	{name: "de at end", text: "foo bar", at: Pos{0, 4}, keys: k("de")},
	{name: "dw on blanks", text: "foo   bar", at: Pos{0, 3}, keys: k("dw")},
	{name: "x wide char", text: "a世界b", at: Pos{0, 1}, keys: k("x")},
	{name: "w wide chars", text: "世界 ok", at: Pos{0, 0}, keys: k("w")},
	{name: "emoji", text: "hi 😀 there", at: Pos{0, 0}, keys: k("wwx")},
	{name: "V count", text: "a\nb\nc\nd", at: Pos{0, 0}, keys: k("V2jd")},
	{name: "v to end of line", text: "hello\nworld", at: Pos{0, 2}, keys: k("v$d")},
	{name: "y then P count", text: "ab", at: Pos{0, 0}, keys: k("yl2P")},
	{name: "o at last line", text: "a", at: Pos{0, 0}, keys: k("ob<esc>")},
	{name: "O at first line", text: "a", at: Pos{0, 0}, keys: k("Ob<esc>")},
	{name: "cc empty text", text: "", at: Pos{0, 0}, keys: k("ccx<esc>")},
	{name: "dd everything", text: "a\nb", at: Pos{0, 0}, keys: k("dddd")},
	{name: "insert arrows", text: "ac", at: Pos{0, 0}, keys: k("i<right>b<esc>")},
	{name: "tab in insert", text: "a", at: Pos{0, 0}, keys: k("i<tab><esc>")},
	{name: "delete key", text: "abc", at: Pos{0, 0}, keys: k("i<delete><esc>")},
	{name: "delete joins", text: "ab\ncd", at: Pos{0, 1}, keys: k("A<delete><esc>")},
	{name: "esc twice", text: "abc", at: Pos{0, 1}, keys: k("<esc><esc>x")},
	{name: "J with paren", text: "f(\n)", at: Pos{0, 0}, keys: k("J")},
	{name: "3w across lines", text: "a b\nc d", at: Pos{0, 0}, keys: k("3w")},
	{name: "d3w across lines", text: "a b\nc d", at: Pos{0, 0}, keys: k("d3w")},
	{name: "yy count past end", text: "a\nb", at: Pos{1, 0}, keys: k("3yyP")},

	// undo / redo
	{name: "u", text: "one two", at: Pos{0, 0}, keys: k("dwu"), textOnly: true},
	{name: "u insert is one step", text: "x", at: Pos{0, 0}, keys: k("Aabc<esc>u"), textOnly: true},
	{name: "u twice", text: "a b c", at: Pos{0, 0}, keys: k("dwdwuu"), textOnly: true},
	{name: "u ctrl+r", text: "a b c", at: Pos{0, 0}, keys: k("dwdwuu<ctrl+r>"), textOnly: true},
	{name: "cw undo is one step", text: "foo bar", at: Pos{0, 0}, keys: k("cwxyz<esc>u"), textOnly: true},
	{name: "dd undo", text: "one\ntwo\nthree", at: Pos{1, 0}, keys: k("ddu"), textOnly: true},
}

// vimKey writes a key the way a vimscript string spells it.
func vimKey(key string) string {
	switch key {
	case "esc":
		return `\<Esc>`
	case "enter":
		return `\<CR>`
	case "backspace":
		return `\<BS>`
	case "delete":
		return `\<Del>`
	case "tab":
		return `\<Tab>`
	case "ctrl+r":
		return `\<C-r>`
	case "ctrl+w":
		return `\<C-w>`
	case "ctrl+u":
		return `\<C-u>`
	case "left", "right", "up", "down", "home", "end":
		return `\<` + strings.ToUpper(key[:1]) + key[1:] + `>`
	case `"`:
		return `\"`
	case `\`:
		return `\\`
	}
	return key
}

type result struct {
	text string
	cur  Pos
}

func runNvim(t *testing.T, nvim string, c tcase) result {
	dir := t.TempDir()
	file := filepath.Join(dir, "buf.txt")
	out := filepath.Join(dir, "out.txt")
	if err := os.WriteFile(file, []byte(c.text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var keys strings.Builder
	for _, key := range c.keys {
		keys.WriteString(vimKey(key))
	}
	keys.WriteString(`\<Esc>`)
	script := fmt.Sprintf(`call setreg('"', '%s', 'c')
call setcursorcharpos(%d, %d)
call feedkeys("%s", "xt")
call writefile(getline(1, '$') + ['@@cursor', line('.') . ' ' . charcol('.')], 'out.txt')
qa!
`, c.reg, c.at.Row+1, c.at.Col+1, keys.String())
	sf := filepath.Join(dir, "run.vim")
	os.WriteFile(sf, []byte(script), 0o600)
	// Relative names: test folders can contain "$", which nvim would read
	// as an environment variable in a path.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, nvim, "--clean", "--headless", "-n", "-i", "NONE", "-S", "run.vim", "buf.txt")
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("nvim: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("nvim wrote no result: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	i := len(lines) - 2
	f := strings.Fields(lines[i+1])
	row, _ := strconv.Atoi(f[0])
	col, _ := strconv.Atoi(f[1])
	return result{text: strings.Join(lines[:i], "\n"), cur: Pos{row - 1, col - 1}}
}

func runOurs(c tcase) result {
	e := New(c.text, Normal)
	if c.reg != "" {
		e.reg = register{text: c.reg}
	}
	e.cur = c.at
	e.setWant()
	for _, key := range c.keys {
		e.Key(key)
	}
	e.Key("esc")
	return result{text: e.Text(), cur: e.Cursor()}
}

func TestAgainstNvim(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not installed: skipping the comparison with real nvim")
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := runNvim(t, nvim, c)
			got := runOurs(c)
			if got.text != want.text || (!c.textOnly && got.cur != want.cur) {
				t.Errorf("keys %q on %q at %v\n  nvim: %q cursor %v\n  ours: %q cursor %v",
					strings.Join(c.keys, " "), c.text, c.at, want.text, want.cur, got.text, got.cur)
			}
		})
	}
}
