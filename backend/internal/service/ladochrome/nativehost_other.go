//go:build !linux && !darwin && !windows

package ladochrome

// DefaultNativeHostLocations finds nothing on an OS LADO does not read
// browser manifests on.
func DefaultNativeHostLocations() []NativeHostLocation { return nil }
