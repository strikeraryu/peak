package ui

import (
	"path"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type token struct {
	text string
	fg   lipgloss.Color
	bold bool
}

// highlighter tokenizes single lines and caches the result. Lines are
// highlighted one at a time, so multi-line constructs (block comments,
// strings) are approximate, which is fine for reading diffs.
type highlighter struct {
	style  *chroma.Style
	mu     sync.Mutex
	cache  map[string][]token
	lexers map[string]chroma.Lexer
}

func newHighlighter(theme string) *highlighter {
	st := styles.Get(theme)
	if st == nil {
		st = styles.Fallback
	}
	return &highlighter{style: st, cache: map[string][]token{}, lexers: map[string]chroma.Lexer{}}
}

func (h *highlighter) lexer(file string) chroma.Lexer {
	ext := path.Ext(file)
	key := ext
	if key == "" {
		key = path.Base(file)
	}
	if l, ok := h.lexers[key]; ok {
		return l
	}
	l := lexers.Match(path.Base(file))
	if l != nil {
		l = chroma.Coalesce(l)
	}
	h.lexers[key] = l
	return l
}

func (h *highlighter) tokens(file, text string) []token {
	h.mu.Lock()
	defer h.mu.Unlock()
	lx := h.lexer(file)
	if lx == nil {
		return []token{{text: text, fg: cFg}}
	}
	key := lx.Config().Name + "\x00" + text
	if t, ok := h.cache[key]; ok {
		return t
	}
	if len(h.cache) > 200000 {
		h.cache = map[string][]token{}
	}
	it, err := lx.Tokenise(nil, text)
	if err != nil {
		return []token{{text: text, fg: cFg}}
	}
	var out []token
	for t := it(); t != chroma.EOF; t = it() {
		v := strings.TrimRight(t.Value, "\n")
		if v == "" {
			continue
		}
		e := h.style.Get(t.Type)
		fg := cFg
		if e.Colour.IsSet() {
			fg = lipgloss.Color(e.Colour.String())
		}
		out = append(out, token{text: v, fg: fg, bold: e.Bold == chroma.Yes})
	}
	h.cache[key] = out
	return out
}

// sgrCache maps fg|bg|bold to an SGR escape sequence for the terminal's
// color profile (truecolor, 256, 16 or none).
var (
	sgrMu    sync.Mutex
	sgrCache = map[string]string{}
	profile  = lipgloss.ColorProfile()
)

func sgr(fg, bg lipgloss.Color, bold bool) string {
	key := string(fg) + "|" + string(bg)
	if bold {
		key += "|b"
	}
	sgrMu.Lock()
	defer sgrMu.Unlock()
	if s, ok := sgrCache[key]; ok {
		return s
	}
	parts := []string{"0"}
	if bold {
		parts = append(parts, "1")
	}
	if fg != "" {
		if seq := profile.Color(string(fg)).Sequence(false); seq != "" {
			parts = append(parts, seq)
		}
	}
	if bg != "" {
		if seq := profile.Color(string(bg)).Sequence(true); seq != "" {
			parts = append(parts, seq)
		}
	}
	s := "\x1b[" + strings.Join(parts, ";") + "m"
	sgrCache[key] = s
	return s
}

// render returns the highlighted line fitted to w columns on background bg.
// It writes escape sequences directly (no lipgloss per token), which keeps
// scrolling fast.
func (h *highlighter) render(file, text string, w int, bg lipgloss.Color, plain bool) string {
	text = expandTabs(text)
	var toks []token
	if plain {
		toks = []token{{text: text, fg: cFg}}
	} else {
		toks = h.tokens(file, text)
	}
	var b strings.Builder
	b.Grow(len(text) + 64)
	used := 0
	for _, t := range toks {
		if used >= w {
			break
		}
		s := t.text
		sw := runewidth.StringWidth(s)
		if used+sw > w {
			s = runewidth.Truncate(s, w-used, "")
			sw = runewidth.StringWidth(s)
		}
		b.WriteString(sgr(t.fg, bg, t.bold))
		b.WriteString(s)
		used += sw
	}
	if used < w {
		b.WriteString(sgr("", bg, false))
		b.WriteString(strings.Repeat(" ", w-used))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}
