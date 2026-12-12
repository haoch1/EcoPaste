package clipboard

import "golang.org/x/sys/windows"

func localVolume(volume string) bool {
	if len(volume) != 2 || volume[1] != ':' {
		return false
	}
	drive, err := windows.UTF16PtrFromString(volume + "\\")
	if err != nil {
		return false
	}
	switch windows.GetDriveType(drive) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM, windows.DRIVE_RAMDISK:
		return true
	}
	return false
}
