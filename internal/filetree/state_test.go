package filetree

import (
	"os"
	"path/filepath"
	"testing"
)

// Le journal trop gros passe dans .old, et celui qui l'a déjà ouvert continue d'y écrire.
func TestRotateLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	if err := RotateLog(path, 4); err != nil {
		t.Fatalf("journal absent : %v", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	step := func(add string, wantLog, wantOld string) {
		t.Helper()
		if _, err := f.WriteString(add); err != nil {
			t.Fatal(err)
		}
		if err := RotateLog(path, 4); err != nil {
			t.Fatal(err)
		}
		log, _ := os.ReadFile(path)
		old, _ := os.ReadFile(path + ".old")
		if string(log) != wantLog || string(old) != wantOld {
			t.Errorf("après %q : journal %q, .old %q ; attendu %q et %q", add, log, old, wantLog, wantOld)
		}
	}
	step("1234", "1234", "")
	step("5", "", "12345")
	step("ab", "ab", "12345")
	step("cdef", "", "abcdef")
}
