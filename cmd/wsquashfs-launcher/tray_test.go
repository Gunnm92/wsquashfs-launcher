package main

// Tests de --tray sans D-Bus : état du menu (fonction pure), outils du bureau avec un PATH factice,
// lancement à l'ouverture de session (HOME temporaire), analyse des arguments.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/setup"
)

// fakeBin : dossier qui devient le PATH du test, avec des commandes factices (scripts vides).
func fakeBin(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return dir
}

// trayRig : HOME et dossiers de configuration isolés, lanceur factice.
func trayRig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	isolateState(t)
	conf.selfPath = "/usr/local/bin/wsquashfs-launcher"
	return home
}

// TestTrayState : ce que le menu affiche selon l'agent, le manager, la synchro auto et les listes.
func TestTrayState(t *testing.T) {
	managerCfg := savesync.Config{Peers: []savesync.Peer{
		{Name: "aibox", URL: "https://10.0.0.2:9000"},
		{Name: "wsquashfs-manager", URL: "https://10.0.0.5:8790", Manager: true, UI: "http://10.0.0.5:8765"},
	}}
	cases := []struct {
		name     string
		cfg      savesync.Config
		running  bool
		machines []string
		games    []string
		want     trayView
	}{
		{
			name:    "agent arrêté, sans manager, synchro auto inactive",
			cfg:     savesync.Config{},
			running: false,
			want:    trayView{},
		},
		{
			name:     "agent actif, manager déclaré, synchro auto active",
			cfg:      savesync.Config{Auto: true, Peers: managerCfg.Peers},
			running:  true,
			machines: []string{"wsquashfs-manager"},
			games:    []string{"Hollow Knight"},
			want: trayView{
				AgentRunning: true,
				AutoSync:     true,
				ManagerURL:   "http://10.0.0.5:8765",
				Machines:     []string{"wsquashfs-manager"},
				Games:        []string{"Hollow Knight"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := trayState(c.cfg, c.running, c.machines, c.games)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("trayState = %+v, voulu %+v", got, c.want)
			}
		})
	}
}

// TestTrayStateLimites : au plus trayMaxGames jeux et trayMaxMachines machines.
func TestTrayStateLimites(t *testing.T) {
	var games, machines []string
	for i := 0; i < trayMaxGames+5; i++ {
		games = append(games, fmt.Sprintf("jeu %02d", i))
	}
	for i := 0; i < trayMaxMachines+3; i++ {
		machines = append(machines, fmt.Sprintf("machine %02d", i))
	}
	got := trayState(savesync.Config{}, false, machines, games)
	if len(got.Games) != trayMaxGames {
		t.Fatalf("jeux : %d affichés ; voulu %d", len(got.Games), trayMaxGames)
	}
	if len(got.Machines) != trayMaxMachines {
		t.Fatalf("machines : %d affichées ; voulu %d", len(got.Machines), trayMaxMachines)
	}
}

// TestClipboardTools : outils retenus selon la session (Wayland, X11) et le PATH ; sans outil,
// copyToClipboard dit quoi installer.
func TestClipboardTools(t *testing.T) {
	names := func() string {
		var n []string
		for _, c := range clipboardTools() {
			n = append(n, c.name)
		}
		return strings.Join(n, ",")
	}
	fakeBin(t, "wl-copy", "xclip", "xsel")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", "")
	if got := names(); got != "wl-copy" {
		t.Fatalf("Wayland seul : %q, voulu wl-copy", got)
	}
	t.Setenv("DISPLAY", ":0")
	if got := names(); got != "wl-copy,xclip,xsel" {
		t.Fatalf("Wayland et XWayland : %q", got)
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	if got := names(); got != "xclip,xsel" {
		t.Fatalf("X11 : %q", got)
	}
	fakeBin(t, "xsel")
	if got := names(); got != "xsel" {
		t.Fatalf("X11 avec xsel seul : %q", got)
	}
	fakeBin(t, "wl-copy")
	if got := names(); got != "" {
		t.Fatalf("X11 avec wl-copy seul : %q, voulu aucun", got)
	}
	if err := copyToClipboard("wsq://x"); err != errNoClipboard {
		t.Fatalf("sans outil : %v, voulu errNoClipboard", err)
	}
}

// TestTrayTerminal : $TERMINAL d'abord, puis le premier terminal connu ; "" si aucun.
func TestTrayTerminal(t *testing.T) {
	fakeBin(t, "xterm", "konsole")
	t.Setenv("TERMINAL", "")
	if got := trayTerminal(); filepath.Base(got) != "konsole" {
		t.Fatalf("trayTerminal = %q ; voulu konsole", got)
	}
	fakeBin(t, "xterm", "ma-console")
	t.Setenv("TERMINAL", "ma-console")
	if got := trayTerminal(); filepath.Base(got) != "ma-console" {
		t.Fatalf("trayTerminal = %q ; voulu ma-console (TERMINAL)", got)
	}
	fakeBin(t)
	t.Setenv("TERMINAL", "")
	if got := trayTerminal(); got != "" {
		t.Fatalf("trayTerminal = %q sans terminal ; voulu \"\"", got)
	}
}

// TestTerminalArgs : option d'exécution propre à chaque terminal.
func TestTerminalArgs(t *testing.T) {
	argv := []string{"sh", "-c", "echo bonjour", "wsquashfs-launcher", "--doctor"}
	if got := strings.Join(terminalArgs("/usr/bin/gnome-terminal", argv), " "); !strings.HasPrefix(got, "-- sh -c") {
		t.Fatalf("gnome-terminal : %q", got)
	}
	if got := strings.Join(terminalArgs("xterm", argv), " "); !strings.HasPrefix(got, "-e sh -c") {
		t.Fatalf("xterm : %q", got)
	}
	got := terminalArgs("xfce4-terminal", argv)
	if len(got) != 2 || got[0] != "-e" || !strings.Contains(got[1], "'echo bonjour'") {
		t.Fatalf("xfce4-terminal : %q", got)
	}
}

// TestDesktopExec : chemin avec blancs entre guillemets, caractères réservés échappés.
func TestDesktopExec(t *testing.T) {
	if got := desktopExec("/usr/local/bin/wsquashfs-launcher"); got != "/usr/local/bin/wsquashfs-launcher" {
		t.Fatalf("chemin simple : %q", got)
	}
	if got := desktopExec("/opt/jeux livres/wsq"); got != `"/opt/jeux livres/wsq"` {
		t.Fatalf("chemin avec blanc : %q", got)
	}
}

// TestTrayAutostart : --tray on crée le fichier avec la bonne ligne Exec, off le retire ; un
// argument inconnu est refusé sans rien écrire.
func TestTrayAutostart(t *testing.T) {
	home := trayRig(t)
	path := filepath.Join(home, ".config", "autostart", "wsquashfs-launcher-tray.desktop")

	if code := cmdTray([]string{"bidule"}); code != 1 {
		t.Fatalf("--tray bidule : code %d ; voulu 1", code)
	}
	if isFile(path) {
		t.Fatal("fichier créé pour un argument refusé")
	}

	if code := cmdTray([]string{"on"}); code != 0 {
		t.Fatalf("--tray on : code %d", code)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"Exec=/usr/local/bin/wsquashfs-launcher --tray run\n",
		"Type=Application\n",
		"Name=wsquashfs-launcher\n",
		"X-GNOME-Autostart-enabled=true\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("fichier d'autostart sans %q :\n%s", want, text)
		}
	}

	if code := cmdTray([]string{"off"}); code != 0 {
		t.Fatalf("--tray off : code %d", code)
	}
	if isFile(path) {
		t.Fatal("fichier encore présent après --tray off")
	}
	if code := cmdTray([]string{"off"}); code != 0 {
		t.Fatalf("--tray off sans fichier : code %d ; voulu 0", code)
	}
}

// TestTrayAutostartSansLanceur : pas de chemin du lanceur, pas de fichier.
func TestTrayAutostartSansLanceur(t *testing.T) {
	isolateState(t)
	trayRig(t)
	conf.selfPath = ""
	if code := cmdTray([]string{"on"}); code != 1 {
		t.Fatalf("--tray on sans chemin : code %d ; voulu 1", code)
	}
}

// TestTrayPidObsolete : un fichier de PID qui ne désigne pas une icône ne compte pas.
func TestTrayPidObsolete(t *testing.T) {
	trayRig(t)
	if err := os.MkdirAll(agentSrv().Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trayPidFile(), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := trayRunning(); ok {
		t.Fatal("trayRunning vrai pour un processus qui n'est pas une icône")
	}
}

// TestParseArgsTray : --tray et ses arguments passent à la commande.
func TestParseArgsTray(t *testing.T) {
	o, err := parseArgs([]string{"--tray", "on"})
	if err != nil {
		t.Fatal(err)
	}
	if o.action != "tray" || len(o.cmdArgs) != 1 || o.cmdArgs[0] != "on" {
		t.Fatalf("parseArgs(--tray on) = %q %v", o.action, o.cmdArgs)
	}
}

// TestLastGames : seulement les jeux lancés ici, le plus récent d'abord ; les sauvegardes seules, les
// fichiers cachés et les dossiers ne comptent pas.
func TestLastGames(t *testing.T) {
	trayRig(t)
	conf.savesDir = t.TempDir()
	if got := lastGames(); len(got) != 0 {
		t.Fatalf("aucun lancement : %v", got)
	}
	images := filepath.Join(conf.savesDir, ".images")
	for _, d := range []string{"Reçu par synchro/pfx", ".images/dossier"} {
		if err := os.MkdirAll(filepath.Join(conf.savesDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	for name, at := range map[string]time.Time{"Ancien": base, "Récent": base.Add(2 * time.Hour), "Milieu": base.Add(time.Hour), ".tmp": base.Add(3 * time.Hour)} {
		f := filepath.Join(images, name)
		if err := os.WriteFile(f, []byte("/roms/"+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(lastGames(), ","); got != "Récent,Milieu,Ancien" {
		t.Fatalf("lastGames = %s", got)
	}
}

// TestPairCodeRe : le code est repéré dans la sortie de --pair, pas la note qui la suit ou la précède.
func TestPairCodeRe(t *testing.T) {
	code := "wsq://s3cr3t_-X@192.168.1.20:8790#" + strings.Repeat("AB", 32)
	out := "Colle ce code sur l'autre machine (wsquashfs-launcher --sync wsq://…)\n  " + code + "\n"
	if got := pairCodeRe.FindString(out); got != code {
		t.Fatalf("code repéré %q, voulu %q", got, code)
	}
	if got := pairCodeRe.FindString("wsquashfs-launcher --sync wsq://…)"); got != "" {
		t.Fatalf("note prise pour un code : %q", got)
	}
}

// TestTrayStop : --tray stop sans icône (rien à faire, fichier de PID périmé retiré) ; arguments
// refusés.
func TestTrayStop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	if err := os.MkdirAll(agentSrv().Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trayPidFile(), []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := cmdTray([]string{"stop"}); code != 0 {
		t.Fatalf("--tray stop sans icône : code %d", code)
	}
	if isFile(trayPidFile()) {
		t.Fatal("fichier de PID périmé gardé")
	}
	if code := cmdTray([]string{"stop", "x"}); code != 1 {
		t.Fatalf("--tray stop x : code %d ; voulu 1", code)
	}
}

// TestTrayEnsureAgent : l'icône lance l'agent s'il ne tourne pas, une seule fois ; rien s'il tourne.
func TestTrayEnsureAgent(t *testing.T) {
	oldRunning, oldStart := trayAgentRunning, trayAgentStart
	t.Cleanup(func() { trayAgentRunning, trayAgentStart = oldRunning, oldStart })
	running, starts := false, 0
	trayAgentRunning = func() bool { return running }
	trayAgentStart = func() (string, error) { starts++; running = true; return "", nil }
	if !trayEnsureAgent() || starts != 1 {
		t.Fatalf("agent arrêté : lancé %d fois, attendu 1", starts)
	}
	if trayEnsureAgent() || starts != 1 {
		t.Fatalf("agent en marche : relancé (%d lancements)", starts)
	}
}

func TestRunnerUpdateSteps(t *testing.T) {
	none := func(string) string { return "" }
	if got := runnerUpdateSteps(none); len(got) != 1 || got[0].comp != "umu" {
		t.Fatalf("rien d'installé : %+v", got)
	}
	ge := func(f string) string {
		if f == "ge-proton" {
			return "/x/GE-Proton10-1"
		}
		return ""
	}
	got := runnerUpdateSteps(ge)
	if len(got) != 2 || got[1].comp != "ge-proton" {
		t.Fatalf("GE seul : %+v", got)
	}
	all := func(string) string { return "/x" }
	if got := runnerUpdateSteps(all); len(got) != 4 || got[1].comp != "proton-cachyos" || got[3].comp != "optiscaler" {
		t.Fatalf("tout : %+v", got)
	}
}

func TestRunnerReport(t *testing.T) {
	umu := runnerStep{"umu", "umu"}
	ge := runnerStep{"GE-Proton", "ge-proton"}
	opti := runnerStep{"OptiScaler", "optiscaler"}
	same := []toolVersion{{"umu-run", "1.4.4"}, {"UMU-Proton", "UMU-Proton-10.0-4"}}
	offline := "  ✓ OptiScaler v0.9.5\n      " + setup.NoGithub + " : dernière version inconnue"
	for _, c := range []struct {
		name  string
		runs  []runnerResult
		title string
		lines []string
	}{
		{"rien de neuf", []runnerResult{{step: umu, before: same, after: same}}, "Tools : déjà à jour",
			[]string{"umu-run : déjà à jour (1.4.4)", "UMU-Proton : déjà à jour (UMU-Proton-10.0-4)"}},
		{"une mise à jour", []runnerResult{
			{step: umu, before: same, after: same},
			{step: ge, before: []toolVersion{{"GE-Proton", "GE-Proton11-5"}}, after: []toolVersion{{"GE-Proton", "GE-Proton11-6"}}},
		}, "Tools : 1 mise à jour", []string{"GE-Proton : GE-Proton11-5 → GE-Proton11-6", "umu-run : déjà à jour (1.4.4)"}},
		{"première installation", []runnerResult{{step: ge, before: []toolVersion{{"GE-Proton", ""}}, after: []toolVersion{{"GE-Proton", "GE-Proton11-6"}}}},
			"Tools : 1 mise à jour", []string{"GE-Proton : GE-Proton11-6 installé"}},
		{"GitHub muet", []runnerResult{{step: opti, before: []toolVersion{{"OptiScaler", "v0.9.5"}}, after: []toolVersion{{"OptiScaler", "v0.9.5"}}, out: offline}},
			"Tools : " + setup.NoGithub, []string{"OptiScaler : non vérifié, v0.9.5 gardé"}},
		{"échec et mise à jour", []runnerResult{
			{step: umu, before: same, after: []toolVersion{{"umu-run", "1.4.5"}, {"UMU-Proton", "UMU-Proton-10.0-4"}}},
			{step: ge, before: []toolVersion{{"GE-Proton", "GE-Proton11-5"}}, after: []toolVersion{{"GE-Proton", "GE-Proton11-5"}}, out: "réseau\nindisponible", err: errors.New("x")},
		}, "Tools : 1 échec, 1 mise à jour", []string{"umu-run : 1.4.4 → 1.4.5", "GE-Proton : échec — réseau · indisponible"}},
		{"version inconnue (paquet du système)", []runnerResult{{step: umu, before: []toolVersion{{"umu-run", ""}}, after: []toolVersion{{"umu-run", ""}}}},
			"Tools : déjà à jour", []string{"umu-run : géré par le système"}},
	} {
		title, body := runnerReport(c.runs)
		if title != c.title {
			t.Errorf("%s : titre %q, attendu %q", c.name, title, c.title)
		}
		for _, l := range c.lines {
			if !strings.Contains(body, l) {
				t.Errorf("%s : %q absent de %q", c.name, l, body)
			}
		}
	}
}

// TestToolVersions : versions lues là où --setup installe, pas celles de Heroic (jamais mises à jour ici).
func TestToolVersions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	put := func(rel, text string, mode os.FileMode) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{".local/share/Steam/compatibilitytools.d/GE-Proton11-5", ".local/share/Steam/compatibilitytools.d/GE-Proton9-2",
		".local/share/Steam/compatibilitytools.d/UMU-Proton-10.0-4", ".config/heroic/tools/proton/GE-Proton12-1"} {
		put(d+"/proton", "#!/bin/sh\n", 0o755)
		put(d+"/files/bin/wine", "#!/bin/sh\n", 0o755)
	}
	put(".local/share/wsquashfs/umu/version", "1.4.4\n", 0o644)
	if got := toolVersions("umu"); !slices.Equal(got, []toolVersion{{"umu-run", "1.4.4"}, {"UMU-Proton", "UMU-Proton-10.0-4"}}) {
		t.Errorf("umu : %+v", got)
	}
	if got := toolVersions("ge-proton"); !slices.Equal(got, []toolVersion{{"GE-Proton", "GE-Proton11-5"}}) {
		t.Errorf("ge-proton : %+v", got)
	}
	put(".local/share/wsquashfs/fsr4/VERSION", "4.1.0\n", 0o644)
	put(".local/share/wsquashfs/gxvk/VERSION", "v1.2\n", 0o644)
	if got := toolVersions("fsr4"); !slices.Equal(got, []toolVersion{{"FSR4", "4.1.0"}}) {
		t.Errorf("fsr4 : %+v", got)
	}
	if got := toolVersions("gxvk"); !slices.Equal(got, []toolVersion{{"GXVK", "v1.2"}}) {
		t.Errorf("gxvk : %+v", got)
	}
	if got := toolVersions("proton-cachyos"); !slices.Equal(got, []toolVersion{{"Proton-CachyOS", ""}}) {
		t.Errorf("proton-cachyos : %+v", got)
	}
}
