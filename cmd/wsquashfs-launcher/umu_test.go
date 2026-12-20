package main

import (
	"os"
	"path/filepath"
	"testing"
)

// umu-run installé par --setup (~/.local/share/wsquashfs/umu) est trouvé même
// hors du PATH : Steam et Plasma sur le Deck n'ont pas ~/.local/bin.
func TestFindUmuRunSetupDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("WSQUASHFS_UMU", "")
	if got := findUmuRun(); got != "" {
		t.Fatalf("aucun umu installé : %q", got)
	}
	umu := filepath.Join(home, ".local/share/wsquashfs/umu/umu-run")
	if err := os.MkdirAll(filepath.Dir(umu), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(umu, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findUmuRun(); got != umu {
		t.Fatalf("umu de --setup hors PATH : %q, attendu %q", got, umu)
	}
	t.Setenv("WSQUASHFS_UMU", "0")
	if got := findUmuRun(); got != "" {
		t.Fatalf("WSQUASHFS_UMU=0 : %q", got)
	}
}

// Un umu-run du PATH passe avant celui de --setup.
func TestFindUmuRunPathFirst(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("WSQUASHFS_UMU", "")
	for _, p := range []string{filepath.Join(bin, "umu-run"), filepath.Join(home, ".local/share/wsquashfs/umu/umu-run")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := findUmuRun(); got != filepath.Join(bin, "umu-run") {
		t.Fatalf("PATH d'abord : %q", got)
	}
}
