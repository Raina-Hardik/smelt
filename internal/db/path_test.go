package db

import (
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
)

func TestDefaultPathFollowsXDG(t *testing.T) {
	t.Cleanup(xdg.Reload) // runs after t.Setenv restores the variable
	fallback := func() string { t.Setenv("XDG_DATA_HOME", ""); xdg.Reload(); return DefaultPath() }()

	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	xdg.Reload()
	if got, want := DefaultPath(), filepath.Join(dir, "smelt", "history.db"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	t.Setenv("XDG_DATA_HOME", "relative/dir")
	xdg.Reload()
	if got := DefaultPath(); got != fallback {
		t.Errorf("a relative XDG_DATA_HOME must be ignored: got %q, want %q", got, fallback)
	}
}
