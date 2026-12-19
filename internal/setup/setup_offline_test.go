package setup

// API GitHub injoignable : la version installée est gardée, aucune version de repli téléchargée (TASK-012).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// offlineSetup : HOME et dossiers d'installation vides, simulation, faux curl journalisé dont
// l'API échoue (les autres adresses répondent).
func offlineSetup(t *testing.T) (log string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := t.TempDir()
	log = filepath.Join(bin, "curl.log")
	writeExec(t, filepath.Join(bin, "curl"), "#!/bin/sh\necho \"$*\" >> "+log+"\ncase \"$*\" in *api.github.com*) exit 22;; esac\nexit 0\n")
	writeExec(t, filepath.Join(bin, "python3"), "#!/bin/sh\n")
	t.Setenv("PATH", bin)
	oldDry, oldProton, oldUmu, oldOpti, oldGxvk, oldCount := dryRun, protonInstallDir, umuInstallDir, optiscalerDir, gxvkDir, setupCount
	dryRun = true
	protonInstallDir = filepath.Join(home, "protons")
	umuInstallDir = filepath.Join(home, "umu")
	optiscalerDir = filepath.Join(home, "optiscaler")
	gxvkDir = filepath.Join(home, "gxvk")
	t.Cleanup(func() {
		dryRun, protonInstallDir, umuInstallDir, optiscalerDir, gxvkDir, setupCount = oldDry, oldProton, oldUmu, oldOpti, oldGxvk, oldCount
	})
	return log
}

func writeExec(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateOfflineKeepsInstalledVersion(t *testing.T) {
	for _, c := range []struct {
		name    string
		install func(t *testing.T)
		update  func() bool
	}{
		{"GE-Proton", func(t *testing.T) { writeExec(t, filepath.Join(protonInstallDir, "GE-Proton11-17/proton"), "") }, downloadGEProton},
		{"UMU-Proton", func(t *testing.T) { writeExec(t, filepath.Join(protonInstallDir, "UMU-Proton-11.0-2e/proton"), "") }, downloadUmuProton},
		{"proton-cachyos", func(t *testing.T) {
			writeExec(t, filepath.Join(protonInstallDir, "proton-cachyos-11.0-20261201-slr-x86_64/proton"), "")
		}, downloadProtonCachyos},
		{"umu-run", func(t *testing.T) {
			writeExec(t, filepath.Join(umuInstallDir, "umu-run"), "")
			writeExec(t, filepath.Join(umuInstallDir, "version"), "1.9.0\n")
		}, downloadUmu},
		{"OptiScaler", func(t *testing.T) {
			writeExec(t, filepath.Join(optiscalerDir, "OptiScaler.dll"), "")
			writeExec(t, filepath.Join(optiscalerDir, "VERSION"), "v0.9.9\n")
		}, downloadOptiscaler},
		{"GXVK", func(t *testing.T) {
			writeExec(t, filepath.Join(gxvkDir, "x32/glide2x.dll"), "")
			writeExec(t, filepath.Join(gxvkDir, "VERSION"), "v0.9\n")
		}, downloadGxvk},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := offlineSetup(t)
			c.install(t)
			present, installed := setupCount.present, setupCount.installed
			if !c.update() {
				t.Error("échec alors qu'une version est installée")
			}
			if setupCount.present != present+1 || setupCount.installed != installed {
				t.Errorf("présents +%d, installés +%d ; attendu +1 et +0", setupCount.present-present, setupCount.installed-installed)
			}
			if data, _ := os.ReadFile(log); strings.Contains(string(data), "/releases/download/") {
				t.Errorf("téléchargement malgré la version installée :\n%s", data)
			}
		})
	}
}

// Machine vierge : la version de repli est installée, même sans API.
func TestInstallOfflineUsesFallback(t *testing.T) {
	offlineSetup(t)
	// Un Proton d'une autre famille ne compte pas.
	writeExec(t, filepath.Join(protonInstallDir, "UMU-Proton-11.0-2e/proton"), "")
	installed := setupCount.installed
	if !downloadGEProton() || setupCount.installed != installed+1 {
		t.Errorf("GE-Proton de repli non installé (installés +%d)", setupCount.installed-installed)
	}
}

// TestOfflineFallbackNotCalledUpToDate : la version installée est justement celle de repli, mais GitHub
// ne répond pas : non vérifiée, jamais « à jour ».
func TestOfflineFallbackNotCalledUpToDate(t *testing.T) {
	offlineSetup(t)
	writeExec(t, filepath.Join(optiscalerDir, "OptiScaler.dll"), "")
	writeExec(t, filepath.Join(optiscalerDir, "VERSION"), "v0.9.5\n")
	writeExec(t, filepath.Join(protonInstallDir, "GE-Proton11-5/proton"), "")
	kept := setupCount.kept
	if !downloadOptiscaler() || !downloadGEProton() || setupCount.kept != kept+2 {
		t.Errorf("versions dites non vérifiées : %d, attendu 2", setupCount.kept-kept)
	}
}
