package main

// Ménage des sauvegardes : rien n'est perdu après une interruption (TASK-009)
// ni quand le disque des images n'est pas monté (TASK-010).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wsquashfs-launcher/internal/ui"
)

// interruptedClear : état laissé par un --clear coupé juste après la mise de côté de drive_c/users.
func interruptedClear(t *testing.T, game string) (slot string) {
	t.Helper()
	saves := filepath.Join(conf.savesDir, game)
	writeTree(t, saves, map[string]string{
		".users/steamuser/Documents/slot.sav": "progression",
		"pfx/system.reg":                      "reg",
	})
	return filepath.Join(saves, "pfx/drive_c/users/steamuser/Documents/slot.sav")
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s = %q, %v ; attendu %q", path, got, err, want)
	}
}

func TestClearAfterInterruptedClearKeepsSaves(t *testing.T) {
	isolateSaves(t)
	capteUI(t)
	slot := interruptedClear(t, "Jeu")
	clearSaves("Jeu", ui.NewGames([]string{"Jeu"}))
	wantContent(t, slot, "progression")
	if pathExists(filepath.Join(conf.savesDir, "Jeu", "pfx", "system.reg")) {
		t.Error("le reste du prefix n'a pas été retiré")
	}
}

// Deux dossiers de sauvegardes (mis de côté, et recréé depuis) : aucun des deux n'est supprimé.
func TestClearAndEraseRefuseTwoSaveDirs(t *testing.T) {
	for name, run := range map[string]func(string, ui.Games){"clear": clearSaves, "erase": eraseSaves} {
		t.Run(name, func(t *testing.T) {
			isolateSaves(t)
			t.Setenv("WSQUASHFS_BACKUP_DIR", t.TempDir())
			out, _ := capteUI(t)
			slot := interruptedClear(t, "Jeu")
			writeTree(t, filepath.Dir(slot), map[string]string{"slot.sav": "nouvelle partie"})
			run("Jeu", ui.NewGames([]string{"Jeu"}))
			wantContent(t, slot, "nouvelle partie")
			wantContent(t, filepath.Join(conf.savesDir, "Jeu/.users/steamuser/Documents/slot.sav"), "progression")
			if !strings.Contains(out.String(), ".users") {
				t.Errorf("refus non expliqué :\n%s", out.String())
			}
		})
	}
}

func TestEraseAfterInterruptedClearArchivesSaves(t *testing.T) {
	isolateSaves(t)
	backups := t.TempDir()
	t.Setenv("WSQUASHFS_BACKUP_DIR", backups)
	capteUI(t)
	interruptedClear(t, "Jeu")
	eraseSaves("Jeu", ui.NewGames([]string{"Jeu"}))
	if got, _ := filepath.Glob(filepath.Join(backups, "Jeu-*")); len(got) != 1 {
		t.Errorf("archives : %v, attendu une", got)
	}
}

// TestPruneKeepsGamesOfUnavailableImages : image introuvable parce que son dossier est absent ou vide
// (disque ou partage non monté) : le jeu n'est pas orphelin.
func TestPruneKeepsGamesOfUnavailableImages(t *testing.T) {
	for name, mountPoint := range map[string]bool{"dossier absent": false, "point de montage vide": true} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			isolateSaves(t)
			romsIndexDone = nil
			t.Cleanup(func() { romsIndexDone = nil })
			nas := filepath.Join(home, "nas")
			if mountPoint {
				if err := os.MkdirAll(nas, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			score := filepath.Join(conf.savesDir, "Arcade/pfx/drive_c/Arcade/scores.dat")
			writeTree(t, filepath.Dir(score), map[string]string{"scores.dat": "999"})
			writeTree(t, filepath.Join(conf.savesDir, ".images"), map[string]string{"Arcade": filepath.Join(nas, "Arcade.wsquashfs") + "\n"})

			if got := pruneOrphanSaves(); len(got) != 0 {
				t.Errorf("retirés : %v", got)
			}
			wantContent(t, score, "999")

			out, _ := capteUI(t)
			cmdList()
			if s := out.String(); strings.Contains(s, "--clean") || !strings.Contains(s, "inaccessible") {
				t.Errorf("--list annonce un ménage ou tait l'image inaccessible :\n%s", s)
			}
		})
	}
}

// TestPruneKeepsFilesWrittenInGameDir : image vraiment retirée, mais scores écrits dans le dossier du jeu.
func TestPruneKeepsFilesWrittenInGameDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	isolateSaves(t)
	romsIndexDone = nil
	t.Cleanup(func() { romsIndexDone = nil })
	roms := filepath.Join(home, "roms", "win")
	writeTree(t, roms, map[string]string{"Autre.wsquashfs": "hsqs"})
	score := filepath.Join(conf.savesDir, "Arcade/game/scores.dat")
	writeTree(t, filepath.Dir(score), map[string]string{"scores.dat": "999"})
	writeTree(t, filepath.Join(conf.savesDir, "Marqueurs/game"), map[string]string{".wh.ancien.dll": ""})
	writeTree(t, filepath.Join(conf.savesDir, ".images"), map[string]string{
		"Arcade":    filepath.Join(roms, "Arcade.wsquashfs") + "\n",
		"Marqueurs": filepath.Join(roms, "Marqueurs.wsquashfs") + "\n",
	})
	if got := strings.Join(pruneOrphanSaves(), ","); got != "Marqueurs" {
		t.Errorf("retirés : %q, attendu Marqueurs seul", got)
	}
	wantContent(t, score, "999")
}
