package backup

import "golang.org/x/sys/windows"

// Both paths are in the destination directory. Without REPLACE_EXISTING,
// another process creating the target during export wins the race.
func publish(temp, dest string) error {
	from, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0)
}
