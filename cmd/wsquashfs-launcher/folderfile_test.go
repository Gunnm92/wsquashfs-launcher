package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Fichiers de réglages du dossier : le nom caché d'abord, l'ancien « _nom » s'il
// est seul, le caché l'emporte quand les deux existent.
func TestFolderFileHiddenThenOldName(t *testing.T) {
	root := t.TempDir()
	saved := launch.wsquashfsFile
	t.Cleanup(func() { launch.wsquashfsFile = saved })
	launch.wsquashfsFile = filepath.Join(root, "Jeu.wsquashfs")
	hidden, old := filepath.Join(root, ".defaults.autorun"), filepath.Join(root, "_defaults.autorun")

	if got := folderFile("defaults.autorun"); got != hidden {
		t.Errorf("aucun fichier : %q, attendu le nom caché %q", got, hidden)
	}
	_ = os.WriteFile(old, []byte("DXVK=0\n"), 0o644)
	if got := folderFile("defaults.autorun"); got != old {
		t.Errorf("ancien nom seul : %q, attendu %q", got, old)
	}
	_ = os.WriteFile(hidden, []byte("DXVK=1\n"), 0o644)
	if got := folderFile("defaults.autorun"); got != hidden {
		t.Errorf("les deux : %q, le caché doit l'emporter", got)
	}
	// Dossier de jeu installé (chemin terminé par /) : même dossier parent
	launch.wsquashfsFile = filepath.Join(root, "Jeu.pc") + "/"
	if got := folderFile("optiscaler.ini"); got != filepath.Join(root, ".optiscaler.ini") {
		t.Errorf("dossier installé : %q", got)
	}
}

// La couche « dossier » est lue depuis le fichier caché.
func TestLoadLayersReadsHiddenFolderFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "conf"))
	saved := launch.wsquashfsFile
	t.Cleanup(func() { launch.wsquashfsFile = saved; loadLayers("") })
	launch.wsquashfsFile = filepath.Join(root, "Jeu.wsquashfs")
	_ = os.WriteFile(filepath.Join(root, ".defaults.autorun"), []byte("DXVK=0\n"), 0o644)
	loadLayers("CMD=jeu.exe\n")
	if launch.folderLayer != filepath.Join(root, ".defaults.autorun") || autorunVar("DXVK", "1") != "0" {
		t.Errorf("couche dossier : %q, DXVK=%q", launch.folderLayer, autorunVar("DXVK", "1"))
	}
}
