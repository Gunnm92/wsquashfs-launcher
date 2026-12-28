package main

// Fenêtre « Settings » de l'icône : Proton par défaut, composants à installer, dossiers roms, icône à
// l'ouverture de session. La fenêtre est un fichier QML affiché par qml6 (installé avec Plasma) :
// elle reçoit l'état en JSON et rend le choix sur une ligne. Rien n'est lu ni surveillé tant qu'elle
// n'est pas ouverte. Les actions passent par les commandes du lanceur (--setup).

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed tray_settings.qml
var traySettingsQML []byte

// settingsReply : début de la ligne où la fenêtre rend le choix (sortie d'erreur de Qt).
const settingsReply = "WSQ-SETTINGS "

// qmlFallback : qml hors du PATH (Debian). Variable pour les tests.
var qmlFallback = "/usr/lib/qt6/bin/qml"

// errNoQml : pas de quoi afficher la fenêtre.
var errNoQml = errors.New("qml6 absent : installer qt6-declarative (Arch) ou qml-qt6, qml6-module-qtquick-controls, " +
	"qml6-module-qtquick-layouts et qml6-module-qtquick-dialogs (Debian) ; sinon, wsquashfs-launcher --setup help dans un terminal")

// settingsFamily : une famille de Proton proposée par défaut. Version "" : à installer.
type settingsFamily struct {
	Key     string `json:"key"` // valeur de PROTON_DEFAULT
	Label   string `json:"label"`
	Comp    string `json:"comp"` // --setup <comp>
	Version string `json:"version"`
}

// settingsComponent : un composant installable par --setup <Comp>.
type settingsComponent struct {
	Comp      string `json:"comp"`
	Label     string `json:"label"`
	Version   string `json:"version"`
	Installed bool   `json:"installed"`
}

// settingsState : ce que la fenêtre affiche.
type settingsState struct {
	Proton     string              `json:"proton"`
	Families   []settingsFamily    `json:"families"`
	Components []settingsComponent `json:"components"`
	Roms       []string            `json:"roms"`
	Autostart  bool                `json:"autostart"`
}

// settingsChoice : ce que la fenêtre rend. Full : installation complète demandée, rien d'autre.
type settingsChoice struct {
	Proton    string   `json:"proton"`
	Install   []string `json:"install"`
	Roms      []string `json:"roms"`
	Autostart bool     `json:"autostart"`
	Full      bool     `json:"full"`
}

// settingsPlan : ce qui a changé, à appliquer.
type settingsPlan struct {
	autostart *bool
	roms      []string // nil : inchangés
	install   []string // composants de --setup
	proton    string   // "" : inchangé
}

func (p settingsPlan) empty() bool {
	return p.autostart == nil && p.roms == nil && len(p.install) == 0 && p.proton == ""
}

// settingsFamilies : familles de Proton, dans l'ordre proposé.
var settingsFamilies = []settingsFamily{
	{Key: "GE-Proton", Label: "GE-Proton", Comp: "ge-proton"},
	{Key: "proton-cachyos", Label: "Proton-CachyOS", Comp: "proton-cachyos"},
	{Key: "UMU-Proton", Label: "UMU-Proton", Comp: "umu"},
}

// settingsLabels : nom affiché de chaque composant de --setup.
var settingsLabels = map[string]string{
	"ge-proton": "GE-Proton", "proton-cachyos": "Proton-CachyOS", "umu": "umu et UMU-Proton",
	"optiscaler": "OptiScaler", "fsr4": "FSR4 pour Wine (carte AMD)", "gxvk": "GXVK (jeux 3dfx Glide)",
}

// installNames : composants d'un plan, pour les notifications.
func (p settingsPlan) installNames() string {
	names := make([]string, len(p.install))
	for i, comp := range p.install {
		names[i] = settingsLabels[comp]
	}
	return strings.Join(names, ", ")
}

// familyVersion : version lisible du Proton le plus récent d'une famille (GE-Proton11-20-x86_64 →
// 11-20), "" si absent.
func familyVersion(key string) string {
	d := protonFamilyLatest(key)
	if d == "" {
		return ""
	}
	name, _, _ := strings.Cut(filepath.Base(d), "-x86_64")
	if len(name) > len(key) && strings.EqualFold(name[:len(key)], key) {
		name = strings.TrimPrefix(name[len(key):], "-")
	}
	return name
}

// readSettings : état de la machine au moment d'ouvrir la fenêtre.
func readSettings() settingsState {
	st := settingsState{Proton: "GE-Proton", Roms: agentSrv().LoadConfig().Roms, Autostart: isFile(trayAutostartPath())}
	wanted, _ := overrideVar(machineLayerFile(), "PROTON_DEFAULT")
	for _, f := range settingsFamilies {
		if strings.EqualFold(f.Key, wanted) {
			st.Proton = f.Key
		}
		f.Version = familyVersion(f.Key)
		st.Families = append(st.Families, f)
	}
	// Version d'un composant tenu par le système : inconnue, il est quand même installé.
	version := func(comp string) string {
		for _, v := range toolVersions(comp) {
			return v.version
		}
		return ""
	}
	ge, cachy, umuProton := st.Families[0].Version, st.Families[1].Version, st.Families[2].Version
	st.Components = []settingsComponent{
		{Comp: "ge-proton", Version: ge, Installed: ge != ""},
		{Comp: "proton-cachyos", Version: cachy, Installed: cachy != ""},
		{Comp: "umu", Version: version("umu"), Installed: findUmuRun() != "" && umuProton != ""},
		{Comp: "optiscaler", Version: version("optiscaler"), Installed: findOptiscalerDir() != ""},
		{Comp: "fsr4", Version: version("fsr4"), Installed: findFsr4Dll() != ""},
		{Comp: "gxvk", Version: version("gxvk"), Installed: findGxvkDir() != ""},
	}
	for i := range st.Components {
		st.Components[i].Label = settingsLabels[st.Components[i].Comp]
	}
	return st
}

// planSettings : différences entre l'état affiché et le choix rendu. Une famille de Proton absente est
// ajoutée aux installations ; une liste de dossiers vide est ignorée (--setup roms ne sait pas vider).
func planSettings(st settingsState, c settingsChoice) settingsPlan {
	var p settingsPlan
	if c.Autostart != st.Autostart {
		p.autostart = &c.Autostart
	}
	if len(c.Roms) > 0 && !slices.Equal(c.Roms, st.Roms) {
		p.roms = c.Roms
	}
	wanted := slices.Clone(c.Install)
	for _, f := range st.Families {
		if f.Key == c.Proton && f.Key != st.Proton {
			p.proton = f.Key
			if f.Version == "" {
				wanted = append(wanted, f.Comp)
			}
		}
	}
	for _, comp := range st.Components {
		if !comp.Installed && slices.Contains(wanted, comp.Comp) {
			p.install = append(p.install, comp.Comp)
		}
	}
	return p
}

// setProtonDefault : écrit PROTON_DEFAULT dans les réglages machine ; ligne de bilan et nombre d'échecs.
func setProtonDefault(key string) (string, int) {
	if err := agentSrv().SetMachineDefault("PROTON_DEFAULT", key); err != nil {
		return "Proton par défaut non enregistré : " + err.Error(), 1
	}
	return "Proton par défaut : " + key + " (prochain lancement)", 0
}

// applySettings : réglages immédiats. Une famille de Proton pas encore installée attend applyInstalls.
// Retourne les lignes du bilan et le nombre d'échecs.
func applySettings(p settingsPlan, run func(...string) (string, error)) (lines []string, failed int) {
	if p.autostart != nil {
		word := "désactivée"
		if *p.autostart {
			word = "activée"
		}
		if _, err := setTrayAutostart(*p.autostart, launcherExe()); err != nil {
			failed++
			word = "non modifiée, " + err.Error()
		}
		lines = append(lines, "Icône à l'ouverture de session : "+word)
	}
	if p.roms != nil {
		line := "Dossiers roms : " + strings.Join(p.roms, ", ")
		if out, err := run(append([]string{"--setup", "roms"}, p.roms...)...); err != nil {
			failed++
			line = "Dossiers roms non modifiés : " + summarize(out)
		}
		lines = append(lines, line)
	}
	if p.proton != "" && protonFamilyLatest(p.proton) != "" {
		line, n := setProtonDefault(p.proton)
		lines, failed = append(lines, line), failed+n
	}
	return lines, failed
}

// applyInstalls : installe les composants demandés, puis retient la famille de Proton si elle vient
// d'arriver ; sinon l'ancien choix reste.
func applyInstalls(p settingsPlan, run func(...string) (string, error)) (lines []string, failed int) {
	pending := p.proton != "" && protonFamilyLatest(p.proton) == ""
	steps := make([]runnerStep, len(p.install))
	for i, comp := range p.install {
		steps[i] = runnerStep{settingsLabels[comp], comp}
	}
	runs := runSteps(steps, run)
	for _, r := range runs {
		if r.err != nil {
			failed++
		}
	}
	if _, body := runnerReport(runs); body != "" {
		lines = append(lines, body)
	}
	if pending {
		if protonFamilyLatest(p.proton) == "" {
			lines = append(lines, "Proton par défaut inchangé : "+p.proton+" non installé")
		} else {
			line, n := setProtonDefault(p.proton)
			lines, failed = append(lines, line), failed+n
		}
	}
	return lines, failed
}

// settingsWindow : affiche la fenêtre et attend sa fermeture. nil sans erreur : annulée, ou fermée
// avec l'icône (ctx).
func settingsWindow(ctx context.Context, st settingsState) (*settingsChoice, error) {
	qml, err := exec.LookPath("qml6")
	if err != nil {
		if qml = qmlFallback; !isExecutable(qml) {
			return nil, errNoQml
		}
	}
	state, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(conf.cacheDir, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(conf.cacheDir, "settings-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "settings.qml")
	if err := os.WriteFile(file, traySettingsQML, 0o600); err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, qml, file, "--", string(state))
	// Sans terminal, Qt écrit dans journald : le choix se perdrait. Pas de cache QML : le fichier
	// change de nom à chaque fois.
	cmd.Env = append(os.Environ(), "QT_FORCE_STDERR_LOGGING=1", "QT_LOGGING_RULES=qml.info=true;js.info=true",
		"QT_MESSAGE_PATTERN=%{message}", "QML_DISABLE_DISK_CACHE=1")
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fenêtre fermée en erreur (%v) : %s", err, summarize(stderr.String()))
	}
	for _, line := range strings.Split(stderr.String(), "\n") {
		if _, reply, ok := strings.Cut(line, settingsReply); ok {
			var c settingsChoice
			if err := json.Unmarshal([]byte(reply), &c); err != nil {
				return nil, fmt.Errorf("réponse de la fenêtre illisible : %w", err)
			}
			return &c, nil
		}
	}
	return nil, nil
}

// openSettings : « Settings… ». La fenêtre ouverte ne bloque pas les autres actions ; seules les
// installations comptent comme une action longue.
func (a *trayApp) openSettings() {
	if !a.settingsOpen.CompareAndSwap(false, true) {
		return
	}
	a.refresh()
	st := readSettings()
	c, err := settingsWindow(a.winCtx, st)
	a.settingsOpen.Store(false)
	a.refresh()
	switch {
	case err != nil:
		notify("Settings : fenêtre impossible", err.Error())
		return
	case c == nil:
		return
	case c.Full:
		if err := openInTerminal("--setup"); err != nil {
			notify("Installation complète impossible", err.Error()+" : lancer wsquashfs-launcher --setup")
		}
		return
	}
	p := planSettings(st, *c)
	if p.empty() {
		return
	}
	lines, failed := applySettings(p, launcherRun)
	if len(p.install) > 0 {
		if !a.begin() {
			lines, failed = append(lines, "Non installé, une autre action est en cours : "+p.installNames()), failed+1
		} else {
			notify("Settings", "Installation en cours (téléchargements) : "+p.installNames())
			more, n := applyInstalls(p, launcherRun)
			lines, failed = append(lines, more...), failed+n
			a.end()
		}
	}
	title := "Settings : enregistré"
	if failed > 0 {
		title = "Settings : échec"
	}
	notify(title, strings.Join(lines, "\n"))
}
