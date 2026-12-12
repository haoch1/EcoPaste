//go:build !windows

package backup

import "os"

func publish(temp, dest string) error { return os.Link(temp, dest) }
