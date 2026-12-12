package clipboard

import (
	"path/filepath"
	"testing"
)

func TestRejectRemoteAndDevicePathsBeforeLookup(t *testing.T) {
	for _, path := range []string{`\\server.invalid\share\x`, `//server.invalid/share/x`, `\\?\UNC\server.invalid\share\x`, `\\.\pipe\name`} {
		if localVolume(filepath.VolumeName(path)) {
			t.Errorf("unexpected local volume for %q", path)
		}
	}
}
