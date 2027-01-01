package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func copyModel(t *testing.T) *reviewModel {
	m := twoFiles(t)
	m.sess.URL = "https://github.com/acme/api/pull/7"
	m.sess.Number = 7
	m.sess.HeadSHA, m.sess.BaseSHA = "headsha", "basesha"
	return m
}

func rowAtLine(t *testing.T, m *reviewModel, file, line int) int {
	t.Helper()
	for i, r := range m.rows {
		if r.file != file {
			continue
		}
		if _, n, ok := m.target(r); ok && n == line {
			return i
		}
	}
	t.Fatalf("no row for line %d", line)
	return -1
}

func itemText(items []copyItem, label string) string {
	for _, it := range items {
		if it.label == label {
			return it.text
		}
	}
	return ""
}

func TestCopyMenuOnLine(t *testing.T) {
	m := copyModel(t)
	m.cursor = rowAtLine(t, m, 0, 3)
	title, items := m.copyChoices()
	sum := sha256.Sum256([]byte("x.go"))
	want := map[string]string{
		"relative path:line":             "x.go:3",
		"relative path":                  "x.go",
		"link in the PR's Files changed": "https://github.com/acme/api/pull/7/files#diff-" + hex.EncodeToString(sum[:]) + "R3",
		"permalink at this commit":       "https://github.com/acme/api/blob/headsha/x.go#L3",
		"the code":                       "x.go 3",
		"PR link":                        "https://github.com/acme/api/pull/7",
	}
	for label, w := range want {
		if got := itemText(items, label); got != w {
			t.Errorf("%s = %q, want %q", label, got, w)
		}
	}
	if title != "Copy · x.go:3" {
		t.Errorf("title %q", title)
	}
	if items[0].label != "relative path:line" {
		t.Errorf("first item %q", items[0].label)
	}
}

func TestCopyMenuRange(t *testing.T) {
	m := copyModel(t)
	m.visual = rowAtLine(t, m, 0, 5)
	m.cursor = rowAtLine(t, m, 0, 3)
	_, items := m.copyChoices()
	if got := itemText(items, "relative path:line"); got != "x.go:3-5" {
		t.Errorf("range %q", got)
	}
	if got := itemText(items, "permalink at this commit"); got != "https://github.com/acme/api/blob/headsha/x.go#L3-L5" {
		t.Errorf("permalink %q", got)
	}
	if got := itemText(items, "the code"); got != "x.go 3\nx.go 4\nx.go 5" {
		t.Errorf("code %q", got)
	}
}

func TestCopyMenuOnFileHeader(t *testing.T) {
	m := copyModel(t)
	m.cursor = m.rowOfFile(1)
	_, items := m.copyChoices()
	if itemText(items, "relative path:line") != "" || itemText(items, "the code") != "" {
		t.Error("a file header has no line to copy")
	}
	if itemText(items, "relative path") != "y.go" {
		t.Error("relative path missing")
	}
}

func TestYCopiesRelativePath(t *testing.T) {
	m := copyModel(t)
	dir := t.TempDir()
	out, script := filepath.Join(dir, "clip"), filepath.Join(dir, "copy.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.ClipboardCmd = script
	m.cursor = rowAtLine(t, m, 1, 4)
	key(m, "y")
	if b, _ := os.ReadFile(out); string(b) != "y.go" {
		t.Errorf("y copied %q", b)
	}
	key(m, "Y")
	if _, ok := m.overlay.(*copyOverlay); !ok {
		t.Fatal("Y should open the copy menu")
	}
	key(m, "1")
	if b, _ := os.ReadFile(out); string(b) != "y.go:4" {
		t.Errorf("1 copied %q", b)
	}
	if m.overlay != nil {
		t.Error("menu should close after copying")
	}
}
