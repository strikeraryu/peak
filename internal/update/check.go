package update

import (
	"context"
	"time"

	"github.com/strikeraryu/peak/internal/state"
)

// CheckEvery is how often peak looks for a new release on its own.
const CheckEvery = 24 * time.Hour

// Known is the newest release peak saw the last time it looked ("" if it
// never has). Reading it needs no network.
func Known() string { return state.String("update_latest") }

// Due reports whether it's time to look again.
func Due(now time.Time) bool {
	t, err := time.Parse(time.RFC3339, state.String("update_checked_at"))
	return err != nil || now.Sub(t) >= CheckEvery || now.Before(t)
}

// Check looks up the latest release and remembers it, and when it looked.
func Check(ctx context.Context, now time.Time) (string, error) {
	r, err := Latest(ctx)
	if err != nil {
		return "", err
	}
	_ = state.Set(map[string]string{"update_latest": r.Tag, "update_checked_at": now.UTC().Format(time.RFC3339)})
	return r.Tag, nil
}
