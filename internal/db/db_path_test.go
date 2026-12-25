package db

import (
	"os"
	"strings"
	"testing"
)

func TestOpenRelativePathWithFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	d, err := Open("some dir/h.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("some dir/h.db"); err != nil {
		t.Error(err)
	}
}

func TestDSNDriveLetterIsNotAHost(t *testing.T) {
	for in, want := range map[string]string{
		"C:/Users/a b/h.db": "file:///C:/Users/a%20b/h.db",
		"/data/h.db":        "file:///data/h.db",
	} {
		if got, _, _ := strings.Cut(dsn(in), "?"); got != want {
			t.Errorf("dsn(%q) = %q, want %q", in, got, want)
		}
	}
}
