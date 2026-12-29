//go:build !linux && !windows

package ladopriority

import (
	"context"
	"fmt"
)

// moveToScope is Linux-only: other Unix systems have no cgroups. A CPU cap
// there is left to the build tools' own settings, which the session manager
// puts in the worker's environment.
func moveToScope(_ context.Context, opts options) string {
	if opts.cpuLimit == 0 {
		return ""
	}
	return fmt.Sprintf("cpu limit %d not enforced on this system", opts.cpuLimit)
}
