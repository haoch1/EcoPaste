package native

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Validate inputs without starting a browser, opening Explorer or touching
// the current user's startup settings.
func TestExternalURL(t *testing.T) {
	for _, raw := range []string{
		"https://example.org/路径?q=中文", " HTTP://example.org ",
		"mailto:user@example.org", "mailto:user+test@example.org?subject=Hello%20World",
	} {
		if got, err := externalURL(raw); err != nil || got == "" {
			t.Errorf("rejected %q: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"", "plain text", "C:\\Folder\\setup.exe", "\\\\host\\share\\file",
		"file:///C:/setup.exe", "javascript:alert(1)", "shell:AppsFolder",
		"ms-settings:privacy", "//example.org", "https:///file", "http:setup.exe",
		"https://user@example.org", "https://example.org\" -flag", "https://a\\b",
		"https://example.org/\x00extra", "mailto:", "mailto:setup.exe",
		"mailto://example.org", "mailto:bad%0Atext@example.org",
	} {
		if got, err := externalURL(raw); err == nil || got != "" {
			t.Errorf("unsafe external URL %q accepted as %q", raw, got)
		}
	}
}

func TestRunOwnership(t *testing.T) {
	command, err := autoStartCommand("C:\\Program Files\\EcoPaste\\剪贴板.exe")
	if err != nil || command != "\"C:\\Program Files\\EcoPaste\\剪贴板.exe\" --background" {
		t.Fatalf("unexpected startup command %q, %v", command, err)
	}
	if _, err := autoStartCommand("C:\\" + strings.Repeat("🍃", 130) + ".exe"); err == nil {
		t.Fatal("overlong UTF-16 startup value accepted")
	}
	if owned, err := ownsRunValue(command, "", 0, registry.ErrNotExist); owned || err != nil {
		t.Fatal("missing startup value should be available", err)
	}
	if owned, err := ownsRunValue(command, strings.ToLower(command), registry.SZ, nil); !owned || err != nil {
		t.Fatal("own startup entry not recognized", err)
	}
	for _, current := range []string{"", "D:\\Other\\EcoPaste.exe", command + " --other"} {
		if owned, err := ownsRunValue(command, current, registry.SZ, nil); owned || err == nil {
			t.Fatalf("foreign entry %q could be modified", current)
		}
	}
	if owned, err := ownsRunValue(command, command, registry.EXPAND_SZ, nil); owned || err == nil {
		t.Fatal("unexpected value type could be modified")
	}
	denied := errors.New("access denied")
	if owned, err := ownsRunValue(command, "", 0, denied); owned || !errors.Is(err, denied) {
		t.Fatal("registry error masked")
	}
}
