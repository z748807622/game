package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanDirs(t *testing.T) {
	base := t.TempDir()
	var dirs []string
	for _, name := range []string{"bin", "dist", ".tmp"} {
		d := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Join(d, "nested"), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
		dirs = append(dirs, d)
	}

	if err := cleanDirs(dirs...); err != nil {
		t.Fatalf("cleanDirs: %v", err)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", d)
		}
	}
}
