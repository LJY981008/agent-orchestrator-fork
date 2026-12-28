//go:build !linux && !windows

package ladopriority

// niceFromGetpriority is the identity outside Linux, where getpriority
// returns the nice value itself.
func niceFromGetpriority(raw int) int { return raw }
