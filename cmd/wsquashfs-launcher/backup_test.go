package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestDropBackups : archives d'effacement d'un jeu, par nom exact (« : » remplacé par « - », comme
// ArchiveLocal) ; un autre jeu, même au nom qui commence pareil, garde les siennes.
func TestDropBackups(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WSQUASHFS_BACKUP_DIR", dir)
	for _, n := range []string{
		"switch-0100ABC-20261201-101010.tar.zst", "switch-0100ABC-20261201-101010-2.tar.gz",
		"switch-0100ABC2-20261201-101010.tar.zst", "notes.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	n, err := dropBackups("switch:0100ABC")
	if err != nil || n != 2 {
		t.Fatalf("dropBackups : %d, %v (attendu 2)", n, err)
	}
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	sort.Strings(left)
	if len(left) != 2 || left[0] != "notes.txt" || left[1] != "switch-0100ABC2-20261201-101010.tar.zst" {
		t.Errorf("restants : %v", left)
	}
	if n, err := dropBackups("absent"); err != nil || n != 0 {
		t.Errorf("jeu sans archive : %d, %v", n, err)
	}
}
