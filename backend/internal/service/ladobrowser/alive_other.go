//go:build !linux

package ladobrowser

import "context"

// DefaultAlive cannot tell on this system whether a process uses dir, so the
// sweeper keeps every ended session's folder here (TDD #189: Windows and
// macOS keep folders until a later check exists).
func DefaultAlive(_ context.Context, _ string) (bool, error) {
	return false, ErrAliveUnknown
}
