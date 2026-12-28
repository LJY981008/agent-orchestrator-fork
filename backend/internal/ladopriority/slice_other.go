//go:build !linux && !windows

package ladopriority

import "context"

// moveToWorkerSlice is Linux-only: other Unix systems have no cgroups.
func moveToWorkerSlice(context.Context) string { return "" }
