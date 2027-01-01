// Package state keeps small things peak remembers between runs, in
// ~/.peak/state.json: the version What's New was last shown for, when it
// last looked for a new release, and what that release was.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/strikeraryu/peak/internal/session"
)

var mu sync.Mutex

func path() string { return filepath.Join(session.Home(), "state.json") }

func read() map[string]any {
	st := map[string]any{}
	if b, err := os.ReadFile(path()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

// String returns a saved value ("" if there isn't one).
func String(key string) string {
	mu.Lock()
	defer mu.Unlock()
	v, _ := read()[key].(string)
	return v
}

// Set saves values, keeping the others.
func Set(kv map[string]string) error {
	mu.Lock()
	defer mu.Unlock()
	st := read()
	for k, v := range kv {
		st[k] = v
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path(), append(b, '\n'), 0o600)
}
