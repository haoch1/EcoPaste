//go:build !windows

package clipboard

// POSIX systems expose a single volume name.
func localVolume(volume string) bool { return volume == "" }
