package main

// Tests de la fenêtre Settings sans écran : état affiché, choix rendu, actions qui en découlent.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// settingsRig : machine isolée avec GE-Proton et Proton-CachyOS, sans rien d'autre.
func settingsRig(t *testing.T) string {
	t.Helper()
	home := protonRig(t, map[string]string{"GE-Proton11-20-x86_64": "GE-Proton11-20", "proton-cachyos-11.0-2-slr-x86_64_v3": "cachyos-11.0-2-slr"})
	conf.selfPath = "/usr/local/bin/wsquashfs-launcher"
	for _, v := range []string{"WSQUASHFS_FSR4_DIR", "WSQUASHFS_GXVK_DIR"} {
		t.Setenv(v, "")
	}
	return home
}

// TestReadSettings : ce que la fenêtre montre d'une machine.
func TestReadSettings(t *testing.T) {
	home := settingsRig(t)
	st := readSettings()
	if st.Proton != "GE-Proton" || st.Autostart || len(st.Roms) != 0 {
		t.Errorf("machine sans réglage : %+v", st)
	}
	want := map[string]string{"GE-Proton": "11-20", "proton-cachyos": "11.0-2-slr", "UMU-Proton": ""}
	for _, f := range st.Families {
		if v, ok := want[f.Key]; !ok || v != f.Version {
			t.Errorf("famille %+v, attendu %v", f, want)
		}
	}
	installed := map[string]bool{"ge-proton": true, "proton-cachyos": true, "umu": false, "optiscaler": false, "fsr4": false, "gxvk": false}
	if len(st.Components) != len(installed) {
		t.Fatalf("composants : %+v", st.Components)
	}
	for _, c := range st.Components {
		if v, ok := installed[c.Comp]; !ok || v != c.Installed || c.Label == "" {
			t.Errorf("composant %+v", c)
		}
	}

	roms := filepath.Join(home, "roms")
	writeTree(t, home, map[string]string{
		".config/wsquashfs/defaults.autorun":                "FSYNC=1\nPROTON_DEFAULT=Proton-CachyOS\n",
		".config/wsquashfs/agent/agent.json":                `{"roms":["` + roms + `"]}`,
		".config/autostart/wsquashfs-launcher-tray.desktop": "[Desktop Entry]\n",
		".local/share/wsquashfs/optiscaler/OptiScaler.dll":  "MZ",
		".local/share/wsquashfs/optiscaler/VERSION":         "v0.9.5\n",
	})
	st = readSettings()
	if st.Proton != "proton-cachyos" || !st.Autostart || !slices.Equal(st.Roms, []string{roms}) {
		t.Errorf("machine réglée : %+v", st)
	}
	for _, c := range st.Components {
		if c.Comp == "optiscaler" && (!c.Installed || c.Version != "v0.9.5") {
			t.Errorf("OptiScaler : %+v", c)
		}
	}
}

// TestPlanSettings : seul ce qui a changé est appliqué.
func TestPlanSettings(t *testing.T) {
	st := settingsState{Proton: "GE-Proton", Roms: []string{"/a"},
		Families:   []settingsFamily{{Key: "GE-Proton", Comp: "ge-proton", Version: "11-20"}, {Key: "proton-cachyos", Comp: "proton-cachyos", Version: "11.0"}, {Key: "UMU-Proton", Comp: "umu"}},
		Components: []settingsComponent{{Comp: "ge-proton", Installed: true}, {Comp: "proton-cachyos", Installed: true}, {Comp: "umu"}, {Comp: "gxvk"}}}
	same := settingsChoice{Proton: "GE-Proton", Roms: []string{"/a"}}
	if p := planSettings(st, same); !p.empty() {
		t.Errorf("rien changé : %+v", p)
	}
	for _, c := range []struct {
		name  string
		edit  func(*settingsChoice)
		check func(settingsPlan) bool
	}{
		{"famille installée", func(c *settingsChoice) { c.Proton = "proton-cachyos" }, func(p settingsPlan) bool { return p.proton == "proton-cachyos" && len(p.install) == 0 }},
		{"famille absente : installée une fois", func(c *settingsChoice) { c.Proton = "UMU-Proton"; c.Install = []string{"umu"} }, func(p settingsPlan) bool { return p.proton == "UMU-Proton" && slices.Equal(p.install, []string{"umu"}) }},
		{"famille absente : installée sans la cocher", func(c *settingsChoice) { c.Proton = "UMU-Proton" }, func(p settingsPlan) bool { return p.proton == "UMU-Proton" && slices.Equal(p.install, []string{"umu"}) }},
		{"famille inconnue refusée", func(c *settingsChoice) { c.Proton = "bidule" }, settingsPlan.empty},
		{"composants : absents et connus seulement", func(c *settingsChoice) { c.Install = []string{"gxvk", "ge-proton", "uninstall"} }, func(p settingsPlan) bool { return slices.Equal(p.install, []string{"gxvk"}) }},
		{"dossier ajouté", func(c *settingsChoice) { c.Roms = []string{"/a", "/b"} }, func(p settingsPlan) bool { return slices.Equal(p.roms, []string{"/a", "/b"}) }},
		{"liste vidée : ignorée", func(c *settingsChoice) { c.Roms = []string{} }, settingsPlan.empty},
		{"icône à l'ouverture", func(c *settingsChoice) { c.Autostart = true }, func(p settingsPlan) bool { return p.autostart != nil && *p.autostart }},
	} {
		choice := same
		c.edit(&choice)
		if p := planSettings(st, choice); !c.check(p) {
			t.Errorf("%s : %+v", c.name, p)
		}
	}
}

// protonDefaultOnDisk : ligne écrite dans les réglages machine.
func protonDefaultOnDisk() string {
	v, _ := overrideVar(machineLayerFile(), "PROTON_DEFAULT")
	return v
}

// TestApplySettings : dossiers et composants passent par les commandes du lanceur, Proton par les
// réglages machine ; une famille à installer n'est retenue qu'une fois installée.
func TestApplySettings(t *testing.T) {
	home := settingsRig(t)
	on := true
	var calls []string
	run := func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		return "", nil
	}
	lines, failed := applySettings(settingsPlan{autostart: &on, roms: []string{"/a", "/b"}, proton: "proton-cachyos"}, run)
	if failed != 0 || len(lines) != 3 || protonDefaultOnDisk() != "proton-cachyos" || !isFile(trayAutostartPath()) {
		t.Errorf("lignes %q, échecs %d, Proton %q", lines, failed, protonDefaultOnDisk())
	}
	if !slices.Equal(calls, []string{"--setup roms /a /b"}) {
		t.Errorf("commandes : %q", calls)
	}

	// Installation ratée : l'ancien choix reste.
	fail := func(...string) (string, error) { return "réseau indisponible", errors.New("x") }
	if lines, failed := applyInstalls(settingsPlan{install: []string{"umu"}, proton: "UMU-Proton"}, fail); failed == 0 || protonDefaultOnDisk() != "proton-cachyos" {
		t.Errorf("échec : lignes %q, échecs %d, Proton %q", lines, failed, protonDefaultOnDisk())
	}
	// Réussie : la famille devient le défaut.
	ok := func(...string) (string, error) {
		addProton(t, home, "UMU-Proton-11.0-2e", "UMU-Proton-11.0-2e")
		return "", nil
	}
	if lines, failed := applyInstalls(settingsPlan{install: []string{"umu"}, proton: "UMU-Proton"}, ok); failed != 0 || protonDefaultOnDisk() != "UMU-Proton" {
		t.Errorf("réussite : lignes %q, échecs %d, Proton %q", lines, failed, protonDefaultOnDisk())
	}
}

// TestApplySettingsWaitsForInstall : tant que la famille n'est pas installée, rien n'est écrit.
func TestApplySettingsWaitsForInstall(t *testing.T) {
	settingsRig(t)
	lines, failed := applySettings(settingsPlan{install: []string{"umu"}, proton: "UMU-Proton"}, nil)
	if len(lines) != 0 || failed != 0 || protonDefaultOnDisk() != "" {
		t.Errorf("lignes %q, échecs %d, Proton %q", lines, failed, protonDefaultOnDisk())
	}
}

// fakeQml : qml6 factice (script sh) seul dans le PATH.
func fakeQml(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "qml6"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

// TestSettingsWindow : choix rendu, annulation, fenêtre en erreur, qml6 absent ; le fichier
// temporaire ne reste pas.
func TestSettingsWindow(t *testing.T) {
	settingsRig(t)
	conf.cacheDir = t.TempDir()
	st := settingsState{Proton: "GE-Proton"}
	ctx := context.Background()

	// Le script vérifie ce qu'il reçoit : un fichier lisible, puis l'état en dernier.
	fakeQml(t, `[ -s "$1" ] && [ "$2" = "--" ] || exit 9
case "$3" in *'"proton":"GE-Proton"'*) ;; *) exit 8;; esac
echo "qml: avertissement sans rapport" >&2
echo 'WSQ-SETTINGS {"proton":"UMU-Proton","install":["umu"],"roms":["/a b"],"autostart":true}' >&2
`)
	c, err := settingsWindow(ctx, st)
	if err != nil || c == nil || c.Proton != "UMU-Proton" || !slices.Equal(c.Roms, []string{"/a b"}) || !c.Autostart {
		t.Fatalf("choix : %+v, %v", c, err)
	}
	if left, _ := os.ReadDir(conf.cacheDir); len(left) != 0 {
		t.Errorf("fichiers laissés : %v", left)
	}

	fakeQml(t, "exit 0\n")
	if c, err := settingsWindow(ctx, st); c != nil || err != nil {
		t.Errorf("annulation : %+v, %v", c, err)
	}
	fakeQml(t, "echo 'module \"QtQuick.Dialogs\" is not installed' >&2; exit 2\n")
	if c, err := settingsWindow(ctx, st); c != nil || err == nil || !strings.Contains(err.Error(), "QtQuick.Dialogs") {
		t.Errorf("module absent : %+v, %v", c, err)
	}

	// L'icône se ferme : la fenêtre aussi, sans erreur ni choix.
	fakeQml(t, "exec /bin/sleep 30\n")
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if c, err := settingsWindow(short, st); c != nil || err != nil || time.Since(start) > 5*time.Second {
		t.Errorf("icône fermée : %+v, %v, %s", c, err, time.Since(start))
	}
}

// TestSettingsWindowNoQml : sans qml6, l'erreur dit quoi installer.
func TestSettingsWindowNoQml(t *testing.T) {
	settingsRig(t)
	conf.cacheDir = t.TempDir()
	old := qmlFallback
	t.Cleanup(func() { qmlFallback = old })
	qmlFallback = filepath.Join(t.TempDir(), "qml")
	if _, err := settingsWindow(context.Background(), settingsState{}); !errors.Is(err, errNoQml) {
		t.Errorf("sans qml6 : %v", err)
	}
}
