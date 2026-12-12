// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
// Package sourceapp owns the source-application permission model shared by
// clipboard capture, the global shortcut and the settings window. Permissions
// are persisted in SQLite; this package only defines their vocabulary and
// platform defaults.
package sourceapp

import "strings"

// Mode is how clipboard content from one application is handled.
type Mode string

const (
	// ModeAllowed captures content and allows the global shortcut. It is the
	// fallback for applications without a stored permission.
	ModeAllowed Mode = "allowed"
	// ModeBlockCapture keeps the application's copies out of history.
	ModeBlockCapture Mode = "blockCapture"
	// ModeBlockWake ignores the global shortcut while the application is
	// frontmost.
	ModeBlockWake Mode = "blockWake"
	// ModeBlockCaptureAndWake applies both restrictions at once.
	ModeBlockCaptureAndWake Mode = "blockCaptureAndWake"
)

// IsMode reports whether mode is one of the four supported states.
func IsMode(mode Mode) bool {
	switch mode {
	case ModeAllowed, ModeBlockCapture, ModeBlockWake, ModeBlockCaptureAndWake:
		return true
	}
	return false
}

// Origin records who owns the stored permission. A system row is seeded by
// the app and was never changed by the user; a user row keeps the user's
// explicit choice, including "allowed" for an application that the platform
// blocks by default.
type Origin string

const (
	OriginSystem Origin = "system"
	OriginUser   Origin = "user"
)

// IsOrigin reports whether origin is a known permission source.
func IsOrigin(origin Origin) bool {
	return origin == OriginSystem || origin == OriginUser
}

// AppInfo is the platform-independent identity of one desktop application.
// Platform layers discover it from their own application registry.
type AppInfo struct {
	BundleID string
	Name     string
	Path     string
}

// Permission is one application's effective handling and where it came from.
type Permission struct {
	AppID  string
	Mode   Mode
	Origin Origin
}

// Defaults blocks captures from common Windows password managers. These
// are persisted as system rules, so users can explicitly override them.
func Defaults() []Permission {
	executables := []string{
		"1password.exe", "1password7.exe", "keepass.exe", "keepassxc.exe",
		"bitwarden.exe", "dashlane.exe", "enpass.exe", "nordpass.exe", "keeper.exe",
	}
	out := make([]Permission, 0, len(executables))
	for _, id := range executables {
		out = append(out, Permission{AppID: id, Mode: ModeBlockCapture, Origin: OriginSystem})
	}
	return out
}

func DefaultMode(id string) Mode {
	for _, p := range Defaults() {
		if strings.EqualFold(id, p.AppID) {
			return p.Mode
		}
	}
	return ModeAllowed
}
