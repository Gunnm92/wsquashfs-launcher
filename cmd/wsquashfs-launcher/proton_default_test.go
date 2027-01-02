package main

// Tests de PROTON_DEFAULT : la famille de Proton choisie pour la machine.

import (
	"os"
	"path/filepath"
	"testing"
)

// protonRig : HOME isolé, sans umu-run ni Wine du système, avec les Proton donnés (dossier → version).
func protonRig(t *testing.T, protons map[string]string) string {
	t.Helper()
	isolateState(t)
	launch, layers = newLaunchState(), newLayerState()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "")
	conf.sysroot = t.TempDir()
	for dir, version := range protons {
		addProton(t, home, dir, version)
	}
	launch.gamePoint, launch.winePoint = t.TempDir(), t.TempDir()
	return home
}

// addProton : faux Proton dans compatibilitytools.d.
func addProton(t *testing.T, home, dir, version string) {
	t.Helper()
	fakeRunner(t, filepath.Join(home, ".local/share/Steam/compatibilitytools.d", dir), "files/bin/wine", "proton")
	if err := os.WriteFile(filepath.Join(home, ".local/share/Steam/compatibilitytools.d", dir, "version"), []byte("1797275376 "+version+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeRunner : exécutables factices sous root.
func fakeRunner(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

var threeProtons = map[string]string{
	"GE-Proton10-34":            "GE-Proton10-34",
	"GE-Proton11-20-x86_64":     "GE-Proton11-20",
	"proton-cachyos-11.0-1-slr": "cachyos-11.0-1-slr",
	"proton-cachyos-11.0-2-slr": "cachyos-11.0-2-slr",
	"UMU-Proton-11.0-2e-x86_64": "UMU-Proton-11.0-2e",
}

// TestProtonDefaultFamily : la famille choisie passe en premier, dans sa version la plus récente ;
// absente, vide ou inconnue, l'ordre habituel reste.
func TestProtonDefaultFamily(t *testing.T) {
	protonRig(t, threeProtons)
	for _, c := range []struct{ choice, prefix, want string }{
		{"", "", "GE-Proton11-20-x86_64"},
		{"GE-Proton", "", "GE-Proton11-20-x86_64"},
		{"proton-cachyos", "", "proton-cachyos-11.0-2-slr"},
		{"Proton-CachyOS", "11.0-100", "proton-cachyos-11.0-2-slr"},
		{"UMU-Proton", "CachyOS-11.0-100", "UMU-Proton-11.0-2e-x86_64"},
		{"n'importe quoi", "", "GE-Proton11-20-x86_64"},
		// Version exacte du prefix encore installée : gardée.
		{"proton-cachyos", "GE-Proton10-34", "GE-Proton10-34"},
	} {
		launch.protonDefault = c.choice
		if got := filepath.Base(findProtonRunner(c.prefix)); got != c.want {
			t.Errorf("choix %q, prefix %q : %s, attendu %s", c.choice, c.prefix, got, c.want)
		}
	}
}

// TestProtonDefaultMissing : famille choisie absente, le jeu part quand même avec l'ordre habituel.
func TestProtonDefaultMissing(t *testing.T) {
	protonRig(t, map[string]string{"GE-Proton11-20": "GE-Proton11-20"})
	launch.protonDefault = "proton-cachyos"
	if got := filepath.Base(findProtonRunner("")); got != "GE-Proton11-20" {
		t.Errorf("famille absente : %s", got)
	}
}

// TestProtonDefaultWarning : un choix sans effet est dit, avec de quoi le corriger.
func TestProtonDefaultWarning(t *testing.T) {
	protonRig(t, map[string]string{"GE-Proton11-20": "GE-Proton11-20"})
	for choice, warned := range map[string]bool{"": false, "GE-Proton": false, "ge-proton": false, "UMU-Proton": true, "bidule": true} {
		launch.protonDefault = choice
		if got := protonDefaultWarning(); (got != "") != warned {
			t.Errorf("PROTON_DEFAULT=%s : avertissement %q, attendu %v", choice, got, warned)
		}
	}
}

// TestProtonDefaultGamescope : Proton-CachyOS choisi reste remplacé sous gamescope (écran noir).
func TestProtonDefaultGamescope(t *testing.T) {
	protonRig(t, threeProtons)
	launch.protonDefault = "proton-cachyos"
	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "gamescope-0")
	if got := filepath.Base(gamescopeProton(findProtonRunner(""))); got != "GE-Proton11-20-x86_64" {
		t.Errorf("gamescope : %s", got)
	}
}

// TestProtonDefaultMoonshine (TASK-054) : Moonshine pose aussi GAMESCOPE_WAYLAND_DISPLAY
// (wayland-N) pour Steam, sans être gamescope : Proton-CachyOS choisi reste en place.
func TestProtonDefaultMoonshine(t *testing.T) {
	protonRig(t, threeProtons)
	launch.protonDefault = "proton-cachyos"
	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "wayland-3")
	if got := filepath.Base(gamescopeProton(findProtonRunner(""))); got != "proton-cachyos-11.0-2-slr" {
		t.Errorf("Moonshine : %s", got)
	}
}

// TestProtonDefaultYieldsToGame : ce que le jeu impose l'emporte (WINE=, PROTON=, runner joint) ;
// sans rien d'imposé, un jeu seul prend la famille choisie.
func TestProtonDefaultYieldsToGame(t *testing.T) {
	tkg := ".local/share/wsquashfs/wine/wine-tkg"
	for _, c := range []struct {
		name  string
		setup func(home string)
		want  func(home string) string
	}{
		{"rien d'imposé", func(string) {}, func(home string) string {
			return filepath.Join(home, ".local/share/Steam/compatibilitytools.d/proton-cachyos-11.0-2-slr/files/bin/wine")
		}},
		{"WINE=tkg", func(string) { launch.wineVersion = "tkg" }, func(home string) string {
			return filepath.Join(home, tkg, "bin/wine")
		}},
		{"PROTON=UMU-Proton", func(string) { launch.protonVersion = "UMU-Proton" }, func(home string) string {
			return filepath.Join(home, ".local/share/Steam/compatibilitytools.d/UMU-Proton-11.0-2e-x86_64/files/bin/wine")
		}},
		{"runner joint", func(string) {
			fakeRunner(t, filepath.Join(launch.gamePoint, "runners/Joint-Proton"), "files/bin/wine", "proton")
		}, func(string) string { return filepath.Join(launch.gamePoint, "runners/Joint-Proton/files/bin/wine") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := protonRig(t, threeProtons)
			fakeRunner(t, filepath.Join(home, tkg), "bin/wine")
			fakeRunner(t, filepath.Join(home, ".local/share/wsquashfs/umu"), "umu-run")
			t.Setenv("GAMEID", "umu-0")
			t.Setenv("PROTONPATH", "")
			launch.protonDefault = "proton-cachyos"
			c.setup(home)
			selectRunner()
			want, _ := filepath.EvalSymlinks(c.want(home))
			if got, _ := filepath.EvalSymlinks(launch.wineBinary); got != want {
				t.Errorf("runner %s, attendu %s", got, want)
			}
		})
	}
}

// TestProtonDefaultFromLayers : la clé vient des réglages machine, le dossier du jeu l'emporte.
func TestProtonDefaultFromLayers(t *testing.T) {
	home := protonRig(t, nil)
	roms := t.TempDir()
	launch.wsquashfsFile = filepath.Join(roms, "Jeu.wsquashfs")
	if err := os.WriteFile(filepath.Join(launch.gamePoint, "autorun.cmd"), []byte("CMD=jeu.exe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTree(t, filepath.Join(home, ".config/wsquashfs"), map[string]string{"defaults.autorun": "PROTON_DEFAULT=proton-cachyos\n"})
	readAutorun()
	if launch.protonDefault != "proton-cachyos" || launch.protonVersion != "" {
		t.Errorf("machine : protonDefault %q, protonVersion %q", launch.protonDefault, launch.protonVersion)
	}
	writeTree(t, roms, map[string]string{".defaults.autorun": "PROTON_DEFAULT=UMU-Proton\n"})
	readAutorun()
	if launch.protonDefault != "UMU-Proton" {
		t.Errorf("dossier : protonDefault %q", launch.protonDefault)
	}
}
