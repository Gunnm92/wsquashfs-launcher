package savesync

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Remplacement d'une partie par une archive reçue : la partie d'ici reste entière si la mise en place
// échoue (TASK-046 : elle était effacée avant).

func replaceWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// replaceArchive : archive d'une autre machine contenant ces fichiers (chemins à partir du profil).
func replaceArchive(t *testing.T, files map[string]string) *bytes.Buffer {
	t.Helper()
	users := filepath.Join(t.TempDir(), "users")
	for rel, content := range files {
		replaceWrite(t, filepath.Join(users, "deck", rel), content)
	}
	var b bytes.Buffer
	if _, err := writeSaveArchive(&b, users, CollectSaveFiles(users)); err != nil {
		t.Fatal(err)
	}
	return &b
}

func replaceRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("fichier perdu : %v", err)
	}
	return string(data)
}

func replaceLeftovers(t *testing.T, users string) []string {
	t.Helper()
	out, err := filepath.Glob(filepath.Join(filepath.Dir(users), ".wsq-sync-*"))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReplaceFileOverEmptyDir(t *testing.T) {
	users := filepath.Join(t.TempDir(), "users")
	docs := filepath.Join(users, "arcade", "Documents", "Jeu")
	replaceWrite(t, filepath.Join(docs, "partie.sav"), "ancienne")
	if err := os.MkdirAll(filepath.Join(docs, "slot", "vide"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := applySaveArchive(replaceArchive(t, map[string]string{"Documents/Jeu/slot": "neuve"}), users, ""); err != nil {
		t.Fatalf("dossier vide à la place d'un fichier reçu : %v", err)
	}
	if got := replaceRead(t, filepath.Join(docs, "slot")); got != "neuve" {
		t.Errorf("slot = %q, attendu « neuve »", got)
	}
	if left := replaceLeftovers(t, users); len(left) != 0 {
		t.Errorf("restes : %v", left)
	}
}

func TestReplaceFailureKeepsLocal(t *testing.T) {
	users := filepath.Join(t.TempDir(), "users")
	docs := filepath.Join(users, "arcade", "Documents", "Jeu")
	replaceWrite(t, filepath.Join(docs, "a.sav"), "ancien a")
	replaceWrite(t, filepath.Join(docs, "z.sav"), "ancien z")
	// Dossier non vide, hors périmètre (un lien n'est pas une sauvegarde) : le fichier « slot » ne peut
	// pas prendre sa place, alors que « a.sav » est déjà posé.
	if err := os.MkdirAll(filepath.Join(docs, "slot"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("ailleurs", filepath.Join(docs, "slot", "lien")); err != nil {
		t.Fatal(err)
	}
	before := CollectSaveFiles(users)
	err := applySaveArchive(replaceArchive(t, map[string]string{
		"Documents/Jeu/a.sav": "neuf a", "Documents/Jeu/b.sav": "neuf b", "Documents/Jeu/slot": "neuf"}), users, "")
	if err == nil {
		t.Fatal("erreur attendue")
	}
	for name, want := range map[string]string{"a.sav": "ancien a", "z.sav": "ancien z"} {
		if got := replaceRead(t, filepath.Join(docs, name)); got != want {
			t.Errorf("%s = %q, attendu %q", name, got, want)
		}
	}
	if after := CollectSaveFiles(users); saveFingerprint(users, after) != saveFingerprint(users, before) {
		t.Errorf("partie changée : %v, attendu %v", after, before)
	}
	if _, err := os.Lstat(filepath.Join(docs, "slot", "lien")); err != nil {
		t.Errorf("fichier hors périmètre touché : %v", err)
	}
	if left := replaceLeftovers(t, users); len(left) != 0 {
		t.Errorf("restes : %v", left)
	}
}

// Disque qui refuse tout en cours de route : le retour arrière échoue aussi, les anciens fichiers
// restent dans le dossier de côté, nommé dans l'erreur.
func TestReplaceRollbackFailureKeepsAside(t *testing.T) {
	users := filepath.Join(t.TempDir(), "users")
	replaceWrite(t, filepath.Join(users, "arcade", "Documents", "Jeu", "a.sav"), "ancien")
	archive := replaceArchive(t, map[string]string{"Documents/Jeu/a.sav": "neuf"})
	calls := 0
	syncRename = func(from, to string) error {
		if calls++; calls > 1 { // la mise de côté passe, plus rien ensuite
			return errors.New("disque en panne")
		}
		return os.Rename(from, to)
	}
	defer func() { syncRename = os.Rename }()
	err := applySaveArchive(archive, users, "")
	left := replaceLeftovers(t, users)
	if err == nil || len(left) != 1 || !strings.Contains(err.Error(), left[0]) {
		t.Fatalf("dossier gardé et nommé attendu : erreur %v, restes %v", err, left)
	}
	if got := replaceRead(t, filepath.Join(left[0], "old", "arcade", "Documents", "Jeu", "a.sav")); got != "ancien" {
		t.Errorf("copie de côté = %q", got)
	}
}
