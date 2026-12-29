package tui

import (
	"os"
	"testing"
)

// TestMain keeps the whole test binary away from the user's real ~/.allan:
// several TUI commands save config.toml, and a test that runs one must not
// overwrite the live file with test defaults.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "allan-tui-home-")
	if err != nil {
		os.Stderr.WriteString("test home: " + err.Error() + "\n")
		os.Exit(1)
	}
	os.Setenv("HOME", home)
	os.Setenv("ALLAN_SECRETS", "file") // keys go to a file under the temp home, never to the keyring
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
