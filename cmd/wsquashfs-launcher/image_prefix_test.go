package main

// Prefix et autorun.cmd d'une image lus sans unsquashfs (TASK-011).

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImagePrefixWithoutUnsquashfs(t *testing.T) {
	mk, err := exec.LookPath("mksquashfs")
	if err != nil {
		t.Skip("mksquashfs absent")
	}
	build := func(files map[string]string) string {
		src, img := t.TempDir(), filepath.Join(t.TempDir(), "Jeu.wsquashfs")
		writeTree(t, src, files)
		if out, err := exec.Command(mk, src, img, "-comp", "zstd", "-quiet", "-no-progress").CombinedOutput(); err != nil {
			t.Fatalf("mksquashfs : %v %s", err, out)
		}
		return img
	}
	isolateSaves(t)
	batocera := build(map[string]string{"system.reg": "reg", "config_info": "GE", "autorun.cmd": "CMD=jeu.exe\r\n"})
	alone := build(map[string]string{"jeu.exe": "MZ"})
	t.Setenv("PATH", t.TempDir())

	launch.wsquashfsFile = batocera
	initGamePaths()
	if !launch.packagedPrefix || !launch.protonPrefix || launch.savePoint != savesPrefixDir("jeu") {
		t.Errorf("prefix de l'image non vu : packagé %v, proton %v, sauvegardes %s", launch.packagedPrefix, launch.protonPrefix, launch.savePoint)
	}
	if got := squashfsCat(batocera, "autorun.cmd"); got != "CMD=jeu.exe\r\n" {
		t.Errorf("autorun.cmd = %q", got)
	}
	launch.wsquashfsFile = alone
	initGamePaths()
	if launch.packagedPrefix || launch.protonPrefix || launch.savePoint != savesGameDir("jeu") {
		t.Errorf("jeu seul vu comme un prefix : sauvegardes %s", launch.savePoint)
	}
}

// Image illisible : une erreur, pas « pas de prefix ».
func TestImageHasFileUnreadable(t *testing.T) {
	isolateState(t)
	img := filepath.Join(t.TempDir(), "Jeu.wsquashfs")
	writeTree(t, filepath.Dir(img), map[string]string{"Jeu.wsquashfs": "pas une image"})
	if found, err := imageHasFile(img, "system.reg"); err == nil || found {
		t.Errorf("imageHasFile = %v, %v ; attendu une erreur", found, err)
	}
}
