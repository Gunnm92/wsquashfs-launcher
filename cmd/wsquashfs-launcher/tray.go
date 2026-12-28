package main

// Commande --tray : icône de zone de notification (StatusNotifierItem et dbusmenu, en pur Go par
// D-Bus via fyne.io/systray). Le menu lance les actions du lanceur en sous-processus (agent,
// synchro, association, diagnostic, ménage, mise à jour) et affiche leur résultat en notification.
// L'état affiché vient de trayState, fonction pure ; le côté bureau (notifications, presse-papiers,
// terminal, autostart) est dans tray_desktop.go.
//
//   --tray            lance l'icône en arrière-plan et rend la main (une seule à la fois : tray.pid,
//                     dans le dossier de l'agent ; journal tray.log à côté de celui de l'agent)
//   --tray stop       l'arrête
//   --tray on | off   lancement à l'ouverture de session (~/.config/autostart)
//   --tray run        l'icône au premier plan (interne : lancement détaché, ouverture de session)

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"

	"wsquashfs-launcher/internal/filetree"
	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/setup"
	"wsquashfs-launcher/internal/ui"
)

//go:embed tray_icon.png
var trayIcon []byte

const trayUsage = "wsquashfs-launcher --tray  |  --tray stop  |  --tray on | off"

const (
	trayMaxGames    = 15 // derniers jeux lancés proposés dans le menu (emplacements créés d'avance)
	trayMaxMachines = 16 // machines proposées par « Oublier »
	trayMaxRunning  = 4  // jeux en cours proposés par « Quitter » (emplacements créés d'avance)
	trayRefresh     = 10 * time.Second
)

// pairCodeRe : code d'association dans la sortie de --pair, au format de pairCode
// (wsq://SECRET@HÔTE:PORT#EMPREINTE) : la note « --sync wsq://… » ne doit pas être prise pour lui.
var pairCodeRe = regexp.MustCompile(`wsq://[A-Za-z0-9_-]+@[^\s@#]+:[0-9]+#[0-9A-Fa-f]{64}`)

// trayPidFile : PID de l'icône en marche, dans le dossier de l'agent.
func trayPidFile() string {
	return filepath.Join(agentSrv().Dir(), "tray.pid")
}

// trayRunning : PID inscrit dans trayPidFile, s'il est bien une icône.
func trayRunning() (int, bool) {
	data, err := os.ReadFile(trayPidFile())
	if err != nil {
		return 0, false
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid, pid > 0 && isProcessWithArg(pid, "--tray")
}

// isProcessWithArg : le processus pid a arg parmi ses arguments (ligne de commande de /proc).
func isProcessWithArg(pid int, arg string) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	for _, a := range strings.Split(strings.TrimRight(string(data), "\x00"), "\x00") {
		if a == arg {
			return true
		}
	}
	return false
}

// trayView : ce que le menu affiche, calculé sans D-Bus ni fichier (trayState).
type trayView struct {
	AgentRunning bool
	AutoSync     bool
	ManagerURL   string   // interface du manager, "" sans manager ou sans adresse donnée
	Machines     []string // machines associées à l'agent, au plus trayMaxMachines
	Games        []string // derniers jeux lancés, au plus trayMaxGames
}

// trayState : état affiché à partir de valeurs déjà lues (agent, sync.json, machines de l'agent,
// derniers jeux). Ne lit rien, pour être testée seule.
func trayState(cfg savesync.Config, agentRunning bool, machines, games []string) trayView {
	v := trayView{AgentRunning: agentRunning, AutoSync: cfg.Auto}
	if p, ok := savesync.ManagerPeer(cfg); ok {
		v.ManagerURL = p.UI
	}
	v.Machines = machines[:min(len(machines), trayMaxMachines)]
	v.Games = games[:min(len(games), trayMaxGames)]
	return v
}

// lastGames : jeux lancés sur cette machine, du plus récent au plus ancien, d'après
// savesDir/.images/<jeu> (réécrit à chaque lancement par prepareMountDirs). Un jeu dont il n'y a que
// des sauvegardes, reçues d'une autre machine par exemple, n'y est pas.
func lastGames() []string {
	entries, _ := os.ReadDir(filepath.Join(conf.savesDir, ".images"))
	at := make(map[string]time.Time, len(entries))
	var out []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		at[e.Name()] = info.ModTime()
		out = append(out, e.Name())
	}
	slices.SortStableFunc(out, func(x, y string) int { return at[y].Compare(at[x]) })
	return out
}

// trayApp : le menu et son état. Les clics arrivent chacun dans leur goroutine ; mu protège les
// libellés et les listes lues par les clics ; busy : une seule action longue à la fois.
type trayApp struct {
	mu           sync.Mutex
	busy         atomic.Bool     // une action longue tourne
	settingsOpen atomic.Bool     // fenêtre Settings ouverte (n'empêche pas les autres actions)
	pairing      atomic.Bool     // --pair attend une association (n'empêche pas les autres actions)
	closing      atomic.Bool     // sortie en cours : plus de rafraîchissement
	lost         atomic.Bool     // bus de session perdu : attendre son retour et se relancer (waitHost)
	relaunch     bool            // mise à jour réussie : relancer le nouveau binaire après la sortie
	ctx          context.Context // annulé à l'arrêt demandé de l'icône (stop)
	stop         context.CancelFunc
	winCtx       context.Context // fenêtre Settings : fermée avec l'icône, bus perdu compris
	closeWin     context.CancelFunc
	resumed      bool // relancée après la perte du bus (trayResume)

	machines  []string
	games     []string
	running   []string    // jeux en cours (lanceur vivant), lignes « Quitter »
	stopOne   []*trayItem // « Quitter : <jeu> », cachées sans jeu en cours
	status    *trayItem
	agent     *trayItem
	syncItem  *trayItem
	auto      *trayItem
	manager   *trayItem
	pair      *trayItem
	forget    *trayItem
	forgetOne []*trayItem
	gamesMenu *trayItem
	gameSlots []*trayItem
	doctor    *trayItem
	clean     *trayItem
	settings  *trayItem
	update    *trayItem // sous-menu « Mettre à jour »
	updSelf   *trayItem
	updRun    *trayItem
}

// newTrayApp : icône sans menu (build).
func newTrayApp() *trayApp {
	ctx, stop := context.WithCancel(context.Background())
	winCtx, closeWin := context.WithCancel(ctx)
	return &trayApp{ctx: ctx, stop: stop, winCtx: winCtx, closeWin: closeWin}
}

// launcherRun : action du lanceur en sous-processus, sortie capturée, sans couleurs.
func launcherRun(args ...string) (string, error) {
	cmd := exec.Command(launcherExe(), args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// summarize : dernières lignes utiles d'une sortie, 300 caractères au plus (notification).
func summarize(out string) string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return ui.Truncate(strings.Join(lines, " · "), 300)
}

// resultSuffix : fin du titre d'une notification selon le code de sortie.
func resultSuffix(err error) string {
	if err == nil {
		return " : terminé"
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf(" : échec (code %d)", ee.ExitCode())
	}
	return " : échec"
}

// onClick : appelle fn à chaque clic sur item.
func onClick(item *systray.MenuItem, fn func()) {
	go func() {
		for range item.ClickedCh {
			fn()
		}
	}()
}

// build : crée le menu (depuis onReady, comme l'exige systray).
func (a *trayApp) build() {
	add := func(title, tooltip string, click func()) *trayItem {
		item := systray.AddMenuItem(title, tooltip)
		onClick(item, click)
		return newTrayItem(item, title)
	}
	a.status = newTrayItem(systray.AddMenuItem("", ""), "")
	a.status.Disable()
	// Jeu en cours (figé, ou Wine qui ne se ferme pas) : visible seulement pendant une partie.
	for i := 0; i < trayMaxRunning; i++ {
		item := systray.AddMenuItem("", "Arrête Wine, puis la partie finit normalement (wsquashfs-launcher --stop)")
		a.stopOne = append(a.stopOne, newTrayItem(item, ""))
		a.stopOne[i].Hide()
		onClick(item, func() { a.stopGame(i) })
	}

	a.agent = add("", "wsquashfs-launcher --agent", a.toggleAgent)
	a.syncItem = add("Synchroniser maintenant", "wsquashfs-launcher --sync", func() { a.runAction("Synchronisation", "--sync") })
	auto := systray.AddMenuItemCheckbox("Synchro auto avec le manager", "Envoi à la sortie d'un jeu, réception de la version la plus récente (wsquashfs-launcher --sync auto)", false)
	onClick(auto, a.toggleAuto)
	a.auto = newTrayItem(auto, "Synchro auto avec le manager")
	a.manager = add("Ouvrir le manager", "Interface de wsquashfs-manager", a.openManager)
	a.manager.Hide()

	systray.AddSeparator()
	a.pair = add("Associer une machine…", "Affiche un code wsq:// à coller dans wsquashfs-manager", a.pairMachine)
	forget := systray.AddMenuItem("Oublier une machine", "wsquashfs-launcher --pair forget <machine>")
	a.forget = newTrayItem(forget, "Oublier une machine")
	for i := 0; i < trayMaxMachines; i++ {
		item := forget.AddSubMenuItem("", "")
		a.forgetOne = append(a.forgetOne, newTrayItem(item, ""))
		a.forgetOne[i].Hide()
		onClick(item, func() { a.forgetMachine(i) })
	}

	systray.AddSeparator()
	games := systray.AddMenuItem("Derniers jeux", "Relancer un jeu")
	a.gamesMenu = newTrayItem(games, "Derniers jeux")
	for i := 0; i < trayMaxGames; i++ {
		g := games.AddSubMenuItem("", "")
		a.gameSlots = append(a.gameSlots, newTrayItem(g, ""))
		a.gameSlots[i].Hide()
		onClick(g, func() { a.launchGame(i) })
	}

	systray.AddSeparator()
	a.doctor = add("Diagnostic", "wsquashfs-launcher --doctor", a.diagnose)
	a.clean = add("Ménage", "wsquashfs-launcher --clean", func() { a.runAction("Ménage", "--clean") })
	a.settings = add("Settings…", "Proton par défaut, composants à installer, dossiers roms", a.openSettings)
	update := systray.AddMenuItem("Mettre à jour", "Le lanceur, ou ses outils (Proton, umu, OptiScaler)")
	a.update = newTrayItem(update, "Mettre à jour")
	updSelf := update.AddSubMenuItem("Lanceur", "wsquashfs-launcher --update")
	onClick(updSelf, a.updateLauncher)
	a.updSelf = newTrayItem(updSelf, "Lanceur")
	updRun := update.AddSubMenuItem("Tools",
		"umu et UMU-Proton, puis Proton-CachyOS, GE-Proton et OptiScaler s'ils sont installés (wsquashfs-launcher --setup …) ; anciennes versions de Proton retirées")
	onClick(updRun, a.updateRunners)
	a.updRun = newTrayItem(updRun, "Tools")

	systray.AddSeparator()
	quit := systray.AddMenuItem("Quitter", "Ferme l'icône ; l'agent et les jeux restent en marche")
	onClick(quit, a.quit)
}

// setLong : libellé et état d'une entrée d'action longue (désactivée, « … » pendant une action).
// Appelé avec mu tenu.
func (a *trayApp) setLong(item *trayItem, title string) {
	if a.busy.Load() {
		item.SetTitle(title + " …")
		item.Disable()
		return
	}
	item.SetTitle(title)
	item.Enable()
}

// refresh : recalcule l'état et met à jour libellés et cases.
func (a *trayApp) refresh() {
	if a.closing.Load() {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	_, running := agentSrv().Running()
	v := trayState(savesync.LoadConfig(), running, agentNames(), lastGames())
	if running {
		a.status.SetTitle("Agent : actif")
		a.setLong(a.agent, "Arrêter l'agent")
	} else {
		a.status.SetTitle("Agent : arrêté")
		a.setLong(a.agent, "Démarrer l'agent")
	}
	a.setLong(a.syncItem, "Synchroniser maintenant")
	if v.AutoSync {
		a.auto.Check()
	} else {
		a.auto.Uncheck()
	}
	if v.ManagerURL != "" {
		a.manager.Show()
	} else {
		a.manager.Hide()
	}
	if a.pairing.Load() {
		a.pair.SetTitle("Associer une machine… (code en attente)")
		a.pair.Disable()
	} else {
		a.pair.SetTitle("Associer une machine…")
		a.pair.Enable()
	}

	a.machines = v.Machines
	for i, item := range a.forgetOne {
		if i < len(v.Machines) {
			item.Show()
			a.setLong(item, v.Machines[i])
		} else {
			item.Hide()
		}
	}
	if len(v.Machines) == 0 {
		a.forget.Disable()
	} else {
		a.forget.Enable()
	}

	a.games = v.Games
	if len(v.Games) == 0 {
		a.gamesMenu.Disable()
	} else {
		a.gamesMenu.Enable()
	}
	for i, g := range a.gameSlots {
		if i >= len(v.Games) {
			g.Hide()
			continue
		}
		g.SetTitle(shownName(v.Games[i]))
		g.Show()
	}

	a.running = runningStopGames()
	a.running = a.running[:min(len(a.running), trayMaxRunning)]
	for i, item := range a.stopOne {
		if i < len(a.running) {
			item.SetTitle("Quitter : " + a.running[i])
			item.Show()
		} else {
			item.Hide()
		}
	}

	a.setLong(a.doctor, "Diagnostic")
	a.setLong(a.clean, "Ménage")
	if a.settingsOpen.Load() {
		a.settings.Disable()
	} else {
		a.settings.Enable()
	}
	a.setLong(a.update, "Mettre à jour")
	a.setLong(a.updSelf, "Lanceur")
	a.setLong(a.updRun, "Tools")
}

// begin : réserve l'action longue ; faux (et notification) si une autre tourne déjà.
func (a *trayApp) begin() bool {
	if !a.busy.CompareAndSwap(false, true) {
		notify("wsquashfs-launcher", "Une action est déjà en cours")
		return false
	}
	a.refresh()
	return true
}

// end : libère l'action longue et rafraîchit le menu.
func (a *trayApp) end() {
	a.busy.Store(false)
	a.refresh()
}

// runAction : action longue du lanceur (sous-processus), résultat en notification.
func (a *trayApp) runAction(label string, args ...string) {
	if !a.begin() {
		return
	}
	defer a.end()
	out, err := launcherRun(args...)
	notify(label+resultSuffix(err), summarize(out))
}

// machineAt, gameAt : nom de la ligne i du menu (« Oublier », « Jeux »), "" hors de la liste.
func (a *trayApp) machineAt(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < len(a.machines) {
		return a.machines[i]
	}
	return ""
}

// stopGame : --stop du jeu en cours de la ligne i. Pas une action longue : possible
// pendant une autre action (le lanceur du jeu fait l'arrêt de son côté).
func (a *trayApp) stopGame(i int) {
	a.mu.Lock()
	name := ""
	if i < len(a.running) {
		name = a.running[i]
	}
	a.mu.Unlock()
	if name == "" {
		return
	}
	out, err := launcherRun("--stop", name)
	notify("Quitter "+name+resultSuffix(err), summarize(out))
	a.refresh()
}

func (a *trayApp) gameAt(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < len(a.games) {
		return a.games[i]
	}
	return ""
}

// trayAgentRunning, trayAgentStart : état et démarrage de l'agent (variables : remplacées dans les tests).
var (
	trayAgentRunning = func() bool { _, ok := agentSrv().Running(); return ok }
	trayAgentStart   = func() (string, error) { return launcherRun("--agent") }
)

// trayEnsureAgent : l'icône démarre l'agent s'il ne tourne pas (ouverture de session : --tray on lance
// l'icône, qui lance l'agent ; arrêté depuis le menu, il le reste jusqu'au prochain lancement de
// l'icône). Notification seulement en cas d'échec. Vrai si l'agent a été lancé.
func trayEnsureAgent() bool {
	if trayAgentRunning() {
		return false
	}
	if out, err := trayAgentStart(); err != nil {
		notify("Agent : démarrage"+resultSuffix(err), summarize(out))
		return false
	}
	return true
}

func (a *trayApp) toggleAgent() {
	if _, running := agentSrv().Running(); running {
		a.runAction("Agent : arrêt", "--agent", "stop")
	} else {
		a.runAction("Agent : démarrage", "--agent")
	}
}

// toggleAuto : synchro automatique avec le manager (sync.json).
func (a *trayApp) toggleAuto() {
	next, err := savesync.UpdateConfig(func(cfg savesync.Config) (savesync.Config, error) {
		return savesync.AutoSet(cfg, !cfg.Auto)
	})
	switch {
	case err != nil:
		notify("Synchro auto non modifiée", err.Error())
	case next.Auto:
		notify("Synchro auto activée", "La partie part au manager à la sortie d'un jeu ; le manager envoie ici sa version la plus récente (agent lancé)")
	default:
		notify("Synchro auto désactivée", "")
	}
	a.refresh()
}

// openManager : ouvre l'interface du manager déclaré (openURL), adresse donnée par sa déclaration.
func (a *trayApp) openManager() {
	p, ok := savesync.ManagerPeer(savesync.LoadConfig())
	if !ok || p.UI == "" {
		notify("Adresse du manager inconnue", "Le manager la donne en déclarant la machine")
		return
	}
	if err := openURL(p.UI); err != nil {
		notify("Ouverture du manager impossible", err.Error())
	}
}

// pairMachine : --pair en arrière-plan, sans bloquer les autres actions pendant l'attente ; le code part dans le presse-papiers, le résultat en
// notification (dernière ligne non vide de la sortie).
func (a *trayApp) pairMachine() {
	if !a.pairing.CompareAndSwap(false, true) {
		return
	}
	a.refresh()
	defer func() {
		a.pairing.Store(false)
		a.refresh()
	}()
	r, w, err := os.Pipe()
	if err != nil {
		notify("Association impossible", err.Error())
		return
	}
	cmd := exec.Command(launcherExe(), "--pair")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		w.Close()
		r.Close()
		notify("Association impossible", err.Error())
		return
	}
	w.Close()
	var lines []string
	copied := false
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines = append(lines, line)
		if code := pairCodeRe.FindString(line); code != "" && !copied {
			copied = true
			if err := copyToClipboard(code); err != nil {
				notify("Code d'association : "+code, "Pas copié : "+err.Error())
			} else {
				notify("Code d'association copié", "Colle-le sur l'autre machine (wsquashfs-launcher --sync wsq://…) ou dans wsquashfs-manager ; usage unique")
			}
		}
	}
	r.Close()
	err = cmd.Wait()
	last := ""
	if len(lines) > 0 {
		last = lines[len(lines)-1]
	}
	notify("Association"+resultSuffix(err), last)
}

// forgetMachine : --pair forget <machine> de la ligne i.
func (a *trayApp) forgetMachine(i int) {
	name := a.machineAt(i)
	if name == "" {
		return
	}
	a.runAction("Oubli de "+name, "--pair", "forget", name)
}

// launchGame : jeu lancé en détaché, par son image mémorisée (ou trouvée dans les roms/).
func (a *trayApp) launchGame(i int) {
	key := a.gameAt(i)
	img, name := gameImage(key), shownName(key)
	if key == "" || img == "" || !pathExists(img) {
		notify("Lancement impossible", "image de "+name+" introuvable")
		return
	}
	if err := startDetached(launcherExe(), img); err != nil {
		notify("Lancement impossible", err.Error())
		return
	}
	notify("Jeu lancé", name)
}

// diagnose : --doctor json ; s'il y a des problèmes, le rapport s'ouvre dans un terminal.
func (a *trayApp) diagnose() {
	if !a.begin() {
		return
	}
	defer a.end()
	out, _ := launcherRun("--doctor", "json") // code 1 si rien ne peut être lancé : le rapport suit
	var rep doctorJSON
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		notify("Diagnostic : réponse illisible", summarize(out))
		return
	}
	problems := 0
	for _, sec := range rep.Sections {
		for _, it := range sec.Items {
			if it.Status == "missing" {
				problems++
			}
		}
	}
	if problems == 0 {
		notify("Diagnostic", rep.Verdict)
		return
	}
	notify("Diagnostic : "+ui.Plural(problems, "problème", "problèmes"), "Rapport ouvert dans un terminal")
	if err := openInTerminal("--doctor"); err != nil {
		notify("Diagnostic", err.Error()+" : lancer wsquashfs-launcher --doctor")
	}
}

// updateLauncher : --update ; en cas de succès, l'icône se relance avec le nouveau binaire.
func (a *trayApp) updateLauncher() {
	if !a.begin() {
		return
	}
	out, err := launcherRun("--update")
	notify("Mise à jour"+resultSuffix(err), summarize(out))
	if err == nil {
		a.relaunch = true
		a.quit()
		return // busy reste tenu : la sortie suit
	}
	a.end()
}

// runnerStep : une mise à jour d'outil (--setup <comp>).
type runnerStep struct {
	label string
	comp  string
}

// toolInstalled : chemin d'un outil installé, "" sinon (Proton d'une famille, ou OptiScaler).
func toolInstalled(comp string) string {
	if comp == "optiscaler" {
		return findOptiscalerDir()
	}
	return protonFamilyLatest(comp)
}

// runnerUpdateSteps : umu toujours (runtime de tous les Proton) ; Proton-CachyOS, GE-Proton et
// OptiScaler seulement s'ils sont déjà installés, pour ne rien installer d'office. installed : toolInstalled.
func runnerUpdateSteps(installed func(string) string) []runnerStep {
	steps := []runnerStep{{"umu", "umu"}}
	if installed("proton-cachyos") != "" {
		steps = append(steps, runnerStep{"Proton-CachyOS", "proton-cachyos"})
	}
	if installed("ge-proton") != "" {
		steps = append(steps, runnerStep{"GE-Proton", "ge-proton"})
	}
	if installed("optiscaler") != "" {
		steps = append(steps, runnerStep{"OptiScaler", "optiscaler"})
	}
	return steps
}

// toolVersion : version installée d'un outil, "" si absent ou inconnue.
type toolVersion struct{ name, version string }

// toolVersions : versions de ce que « --setup comp » met à jour, lues là où il installe.
func toolVersions(comp string) []toolVersion {
	switch comp {
	case "umu":
		data, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".local/share/wsquashfs/umu/version"))
		return []toolVersion{{"umu-run", strings.TrimSpace(string(data))}, {"UMU-Proton", setupProtonVersion(reUmu)}}
	case "proton-cachyos":
		return []toolVersion{{"Proton-CachyOS", setupProtonVersion(reCachyos)}}
	case "ge-proton":
		return []toolVersion{{"GE-Proton", setupProtonVersion(reGEProton)}}
	case "optiscaler":
		return []toolVersion{{"OptiScaler", optiscalerVersion()}}
	case "fsr4":
		return []toolVersion{{"FSR4", setupVersionFile("fsr4")}}
	case "gxvk":
		return []toolVersion{{"GXVK", setupVersionFile("gxvk")}}
	}
	return nil
}

// setupVersionFile : fichier VERSION écrit par --setup dans ~/.local/share/wsquashfs/<dir>, "" si absent.
func setupVersionFile(dir string) string {
	return firstLineOf(filepath.Join(os.Getenv("HOME"), ".local/share/wsquashfs", dir, "VERSION"))
}

// setupProtonVersion : dossier du Proton le plus récent d'une famille parmi ceux de --setup. Ceux de Heroic
// et du système ne comptent pas : plus récents, ils cacheraient la mise à jour.
func setupProtonVersion(family *regexp.Regexp) string {
	best := ""
	dirs, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".local/share/Steam/compatibilitytools.d", "*"))
	for _, d := range dirs {
		if name := filepath.Base(d); family.MatchString(d) && isExecutable(filepath.Join(d, "proton")) && (best == "" || versionLess(best, name)) {
			best = name
		}
	}
	return best
}

// runnerResult : une étape faite, avec les versions d'avant et d'après.
type runnerResult struct {
	step          runnerStep
	before, after []toolVersion
	out           string
	err           error
}

// runnerReport : titre et corps de la notification. Par outil, la version d'avant et la nouvelle, ou
// « déjà à jour » ; ce qui a changé ou échoué d'abord, la notification pouvant être coupée.
func runnerReport(runs []runnerResult) (string, string) {
	failed, updated, unchecked := 0, 0, 0
	var first, rest []string
	for _, r := range runs {
		offline := strings.Contains(r.out, setup.NoGithub)
		if offline {
			unchecked++
		}
		for i, now := range r.after {
			old := r.before[i].version
			switch {
			case now.version != old && old == "":
				updated++
				first = append(first, now.name+" : "+now.version+" installé")
			case now.version != old:
				updated++
				first = append(first, now.name+" : "+old+" → "+now.version)
			case r.err != nil: // dit une fois pour l'étape, plus bas
			case now.version == "":
				rest = append(rest, now.name+" : géré par le système")
			case offline:
				rest = append(rest, now.name+" : non vérifié, "+now.version+" gardé")
			default:
				rest = append(rest, now.name+" : déjà à jour ("+now.version+")")
			}
		}
		if r.err != nil {
			failed++
			first = append(first, r.step.label+resultSuffix(r.err)+" — "+summarize(r.out))
		}
	}
	var parts []string
	if failed > 0 {
		parts = append(parts, ui.Plural(failed, "échec", "échecs"))
	}
	if updated > 0 {
		parts = append(parts, ui.Plural(updated, "mise à jour", "mises à jour"))
	}
	if len(parts) == 0 {
		parts = []string{"déjà à jour"}
		if unchecked > 0 {
			parts[0] = setup.NoGithub
		}
	}
	return "Tools : " + strings.Join(parts, ", "), ui.Truncate(strings.Join(append(first, rest...), "\n"), 500)
}

// runSteps : --setup de chaque outil, avec les versions d'avant et d'après.
func runSteps(steps []runnerStep, run func(...string) (string, error)) []runnerResult {
	runs := make([]runnerResult, len(steps))
	for i, st := range steps {
		r := runnerResult{step: st, before: toolVersions(st.comp)}
		r.out, r.err = run("--setup", st.comp)
		r.after = toolVersions(st.comp)
		runs[i] = r
	}
	return runs
}

// updateRunners : met à jour umu, les Proton et OptiScaler installés. Refusé pendant une partie : le ménage
// des anciennes versions pourrait retirer le Proton en usage.
func (a *trayApp) updateRunners() {
	if games := runningStopGames(); len(games) > 0 {
		notify("Tools : pas maintenant", "Quitte d'abord "+strings.Join(games, ", ")+
			" : la mise à jour retire les anciennes versions de Proton.")
		return
	}
	if !a.begin() {
		return
	}
	defer a.end()
	notify("Tools", "Mise à jour en cours (téléchargements possibles)…")
	title, body := runnerReport(runSteps(runnerUpdateSteps(toolInstalled), launcherRun))
	notify(title, body)
}

// quit : sortie de l'icône (l'agent et les jeux ne sont pas arrêtés).
func (a *trayApp) quit() {
	a.closing.Store(true)
	a.stop()
	systray.Quit()
}

// ready : appelé par systray une fois l'icône enregistrée.
func (a *trayApp) ready() {
	systray.SetIcon(trayIcon)
	systray.SetTooltip("wsquashfs-launcher")
	a.mu.Lock()
	a.build()
	a.mu.Unlock()
	a.refresh()
	go func() {
		// Relancée après la perte du bus : un agent arrêté depuis le menu le reste.
		if !a.resumed && trayEnsureAgent() {
			a.refresh()
		}
	}()
	go func() {
		t := time.NewTicker(trayRefresh)
		defer t.Stop()
		for range t.C {
			a.refresh()
		}
	}()
}

// exit : retire le fichier de PID en sortant ; gardé pendant l'attente du bus (waitHost), pour que
// --tray stop trouve encore l'icône.
func (a *trayApp) exit() {
	a.closeWin()
	if !a.lost.Load() {
		_ = os.Remove(trayPidFile())
	}
}

// cmdTray : --tray [stop | on | off | run].
func cmdTray(args []string) int {
	switch {
	case len(args) == 0:
		return trayStart()
	case len(args) == 1 && args[0] == "stop":
		return trayStop()
	case len(args) == 1 && args[0] == "run":
		return trayRun(false)
	case len(args) == 2 && args[0] == "run" && args[1] == trayResume:
		return trayRun(true)
	case len(args) == 1 && (args[0] == "on" || args[0] == "off"):
		return trayAutostartCmd(args[0] == "on")
	}
	ui.Usage(trayUsage)
	return 1
}

// trayLogPath : journal de l'icône lancée en arrière-plan (à côté de celui de l'agent).
func trayLogPath() string {
	return filepath.Join(filepath.Dir(agentSrv().LogPath()), "tray.log")
}

// trayStartWait : délai laissé à l'icône lancée pour s'inscrire (tray.pid). Variable pour les tests.
var trayStartWait = 3 * time.Second

// trayStart : --tray. Lance « --tray run » hors du terminal (nouvelle session, journal) et rend la
// main ; les erreurs prévisibles (déjà en marche, pas de zone de notification) sont dites ici.
func trayStart() int {
	if pid, ok := trayRunning(); ok {
		ui.StatusLine(ui.Skip, fmt.Sprintf("Icône déjà en marche (pid %d) ; l'arrêter : wsquashfs-launcher --tray stop", pid))
		return 0
	}
	if err := trayHostError(); err != nil {
		ui.Error(err.Error())
		return 1
	}
	logPath := trayLogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	_ = filetree.RotateLog(logPath, filetree.LogMax) // sans gravité : le journal continue
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	defer logf.Close()
	cmd := exec.Command(launcherExe(), "--tray", "run")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	pid := cmd.Process.Pid
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	for deadline := time.Now().Add(trayStartWait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		select {
		case <-exited:
			ui.StatusLine(ui.Fail, "L'icône s'est arrêtée au démarrage, journal : "+logPath)
			return 1
		default:
		}
		if p, ok := trayRunning(); ok && p == pid {
			ui.StatusLine(ui.OK, fmt.Sprintf("Icône lancée (pid %d) ; l'arrêter : wsquashfs-launcher --tray stop", pid))
			return 0
		}
	}
	ui.StatusLine(ui.Skip, fmt.Sprintf("Icône lancée (pid %d), pas encore inscrite ; journal : %s", pid, logPath))
	return 0
}

// trayStopWait : délai laissé à l'icône pour se fermer. Variable pour les tests.
var trayStopWait = 5 * time.Second

// trayStop : --tray stop. Ferme l'icône (SIGTERM : sortie propre, fichier de PID retiré).
func trayStop() int {
	pid, ok := trayRunning()
	if !ok {
		_ = os.Remove(trayPidFile())
		ui.StatusLine(ui.Skip, "Icône : non lancée")
		return 0
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		ui.StatusLine(ui.Fail, fmt.Sprintf("Icône (pid %d) : arrêt impossible (%v)", pid, err))
		return 1
	}
	for deadline := time.Now().Add(trayStopWait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			_ = os.Remove(trayPidFile())
			ui.StatusLine(ui.OK, fmt.Sprintf("Icône arrêtée (pid %d)", pid))
			return 0
		}
	}
	ui.StatusLine(ui.Fail, fmt.Sprintf("Icône (pid %d) toujours là après %s", pid, durationText(trayStopWait)))
	return 1
}

// trayAutostartCmd : --tray on | off.
func trayAutostartCmd(on bool) int {
	path := trayAutostartPath()
	changed, err := setTrayAutostart(on, launcherExe())
	if err != nil {
		ui.StatusLine(ui.Fail, "Lancement à l'ouverture de session : "+err.Error())
		return 1
	}
	switch {
	case on:
		ui.StatusLine(ui.OK, "Icône lancée à l'ouverture de session : "+path)
	case changed:
		ui.StatusLine(ui.OK, "Lancement à l'ouverture de session retiré")
	default:
		ui.StatusLine(ui.Skip, "Pas de lancement à l'ouverture de session")
	}
	return 0
}

// trayRun : --tray run, l'icône au premier plan jusqu'à sa sortie (Quitter, --tray stop, signal).
// Bus de session perdu : elle attend son retour et se relance (resumed : c'est cette relance).
func trayRun(resumed bool) int {
	if pid, ok := trayRunning(); ok {
		ui.StatusLine(ui.Skip, fmt.Sprintf("Icône déjà en marche (pid %d)", pid))
		return 0
	}
	if err := trayHostError(); err != nil {
		ui.Error(err.Error())
		return 1
	}
	if err := os.MkdirAll(agentSrv().Dir(), 0o700); err != nil {
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	if err := os.WriteFile(trayPidFile(), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	// Connexion partagée avec systray et les notifications (dbus.SessionBus).
	conn, err := dbus.SessionBus()
	if err != nil {
		_ = os.Remove(trayPidFile())
		ui.Error("icône impossible : " + err.Error())
		return 1
	}
	app := newTrayApp()
	defer app.stop()
	app.resumed = resumed
	// SIGTERM (--tray stop) ou SIGINT : sortie propre par systray (fichier de PID retiré).
	hook := func() { app.quit() }
	interruptHook.Store(&hook)
	defer interruptHook.Store(nil)
	go app.watchBus(conn)
	systray.Run(app.ready, app.exit)
	argv := []string{launcherExe(), "--tray", "run"}
	back := app.lost.Load() && app.waitHost()
	if back {
		argv = append(argv, trayResume)
	}
	// Fichier de PID retiré dans tous les cas : absent à la sortie, et même PID après exec.
	_ = os.Remove(trayPidFile())
	if back || app.relaunch {
		err := syscall.Exec(argv[0], argv, os.Environ())
		ui.Error("relance impossible : " + err.Error())
		return 1
	}
	return 0
}
