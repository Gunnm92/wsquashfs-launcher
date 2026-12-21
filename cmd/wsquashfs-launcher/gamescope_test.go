package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGamescopeProton : sous gamescope, Proton-CachyOS choisi par défaut cède la
// place à GE-Proton (choix du 21/12), sinon à UMU-Proton ; hors
// gamescope ou pour un autre Proton, rien ne change (écran noir, 21/12).
func TestGamescopeProton(t *testing.T) {
	isolateState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := ".local/share/Steam/compatibilitytools.d/"
	mk := func(name string) string {
		d := filepath.Join(home, c, name)
		writeTree(t, d, map[string]string{"proton": "#!/bin/sh\n", "files/bin/wine": "#!/bin/sh\n"})
		for _, f := range []string{"proton", "files/bin/wine"} {
			if err := os.Chmod(filepath.Join(d, f), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		r, _ := filepath.EvalSymlinks(d)
		return r
	}
	cachy := mk("proton-cachyos-11.0-20261204-slr-x86_64_v3")
	umu := mk("UMU-Proton-11.0-2e-x86_64")
	mk("UMU-Proton-10.0-4")

	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "")
	if got := gamescopeProton(cachy); got != cachy {
		t.Errorf("bureau : %q, Proton-CachyOS doit rester", got)
	}

	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "gamescope-0")
	if got := gamescopeProton(cachy); got != umu {
		t.Errorf("gamescope sans GE-Proton : %q, attendu le dernier UMU-Proton %q", got, umu)
	}
	mk("GE-Proton10-34")
	ge := mk("GE-Proton11-19")
	if got := gamescopeProton(cachy); got != ge {
		t.Errorf("gamescope : %q, attendu le dernier GE-Proton %q", got, ge)
	}
	if got := gamescopeProton(umu); got != umu {
		t.Errorf("UMU-Proton choisi : %q, doit rester", got)
	}
	if got := findProtonRunner(""); got != cachy {
		t.Errorf("findProtonRunner garde son ordre (Proton-CachyOS d'abord) : %q", got)
	}
}

// Sous gamescope avec seulement Proton-CachyOS : il reste (pas d'autre choix).
func TestGamescopeProtonOnlyCachyos(t *testing.T) {
	isolateState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	d := filepath.Join(home, ".local/share/Steam/compatibilitytools.d/proton-cachyos-11.0")
	writeTree(t, d, map[string]string{"proton": "#!/bin/sh\n", "files/bin/wine": "#!/bin/sh\n"})
	_ = os.Chmod(filepath.Join(d, "files/bin/wine"), 0o755)
	t.Setenv("GAMESCOPE_WAYLAND_DISPLAY", "gamescope-0")
	if got := gamescopeProton(d); got != d {
		t.Errorf("seul Proton-CachyOS : %q", got)
	}
}
