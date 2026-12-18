package main

// Fin de partie (TASK-001) : après la sortie du jeu, un processus de Wine/Proton
// (umu.exe, services du préfixe, un programme annexe) peut ne jamais se terminer.
// Toute la chaîne (proton waitforexitandrun → umu-run → lanceur, puis wineserver -w)
// attend alors sans limite : image montée, Wine en mémoire (« fantôme »).
//
// Surveillance : les processus Windows du préfixe sont relevés toutes les
// endPoll. Dès qu'un processus du jeu a été vu puis qu'il n'en reste plus aucun
// pendant EXIT_GRACE secondes, les restes du préfixe sont arrêtés et la chaîne
// de la commande du jeu reçoit SIGTERM. Rien n'est fait tant qu'un processus du
// jeu tourne, ni avant d'en avoir vu un.
//
// --stop (et le tray) : SIGUSR1 au lanceur du jeu, qui fait le même arrêt
// tout de suite, jeu compris.

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wsquashfs-launcher/internal/ui"
)

// endPoll : intervalle de relevé des processus du préfixe.
var endPoll = 2 * time.Second

// procRoot : racine de /proc, surchargeable (tests).
var procRoot = "/proc"

// winProc : processus Windows du préfixe.
type winProc struct {
	pid    int
	path   string // argv0 Windows (C:\…\jeu.exe, ou jeu.exe)
	name   string // nom du .exe, en minuscules
	system bool   // processus de Wine ou de Proton, pas du jeu
}

// isWindowsArgv0 : argv0 d'un processus Wine (chemin Windows, X:\… ou \\?\X:\…).
func isWindowsArgv0(a string) bool {
	a = strings.TrimPrefix(a, `\\?\`)
	return len(a) >= 3 && a[1] == ':' && (a[2] == '\\' || a[2] == '/') &&
		((a[0] >= 'A' && a[0] <= 'Z') || (a[0] >= 'a' && a[0] <= 'z'))
}

// isSystemWinPath : programme de Wine ou de Proton (C:\windows\…, xalia, outils
// du runner), jamais celui du jeu.
func isSystemWinPath(p string) bool {
	l := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(p, `\\?\`), "/", `\`))
	return strings.HasPrefix(l, `c:\windows\`) || strings.Contains(l, `\compatibilitytools.d\`) ||
		strings.HasSuffix(l, `\xalia.exe`)
}

// wineServices : services de Wine, parfois lancés par leur seul nom. Tout autre
// programme sans chemin compte comme le jeu : dans le doute, rien n'est arrêté.
var wineServices = map[string]bool{
	"conhost.exe": true, "explorer.exe": true, "plugplay.exe": true, "rpcss.exe": true, "services.exe": true,
	"svchost.exe": true, "tabtip.exe": true, "wineboot.exe": true, "winedevice.exe": true,
	"winemenubuilder.exe": true, "xalia.exe": true,
}

// isSystemWinProc : processus de Wine ou de Proton d'après son argv0.
func isSystemWinProc(argv0 string) bool {
	if isWindowsArgv0(argv0) {
		return isSystemWinPath(argv0)
	}
	return wineServices[argv0]
}

// isWineProc : programme Windows exécuté par Wine. L'argv0 ne suffit pas : un jeu
// démarré par son lanceur garde le nom donné par celui-ci (« game.exe », « game »),
// sans lettre de lecteur ; /proc/PID/exe est alors le chargeur de Wine (wine,
// wine64-preloader…). Le chargeur qui n'a pas encore démarré le programme a
// son propre chemin pour argv0 : ignoré.
func isWineProc(pid int, argv0 string) bool {
	if isWindowsArgv0(argv0) {
		return true
	}
	exe, err := os.Readlink(fmt.Sprintf("%s/%d/exe", procRoot, pid))
	return err == nil && isWineLoader(exe) && !isWineLoader(argv0)
}

// isWineLoader : chargeur de Wine (wine, wine64, wine-preloader, wine64-preloader).
func isWineLoader(path string) bool {
	switch strings.TrimSuffix(filepath.Base(path), " (deleted)") {
	case "wine", "wine64", "wine-preloader", "wine64-preloader":
		return true
	}
	return false
}

// winExeName : nom du .exe (dernier élément du chemin), en minuscules.
func winExeName(p string) string {
	p = strings.ReplaceAll(p, "/", `\`)
	return strings.ToLower(p[strings.LastIndex(p, `\`)+1:])
}

// prefixEnvMatches : environ contient WINEPREFIX=<préfixe> (ou un sous-chemin : …/pfx/ sous umu).
func prefixEnvMatches(environ, prefix string) bool {
	return prefix != "" && envHas(environ, "WINEPREFIX="+prefix)
}

// readCmdline : arguments d'un processus (vide si illisible ou terminé).
func readCmdline(pid int) []string {
	data, err := os.ReadFile(fmt.Sprintf("%s/%d/cmdline", procRoot, pid))
	if err != nil || len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
}

// procPIDs : PID de tous les processus.
func procPIDs() []int {
	entries, _ := os.ReadDir(procRoot)
	out := []int{}
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid > 0 {
			out = append(out, pid)
		}
	}
	return out
}

// prefixAliases : le préfixe et son chemin réel s'il diffère (lien symbolique).
func prefixAliases(prefix string) []string {
	out := []string{prefix}
	if real, err := filepath.EvalSymlinks(prefix); err == nil && real != prefix {
		out = append(out, real)
	}
	return out
}

// envMatchesAny : environ a WINEPREFIX sous l'un des préfixes.
func envMatchesAny(environ string, prefixes []string) bool {
	for _, p := range prefixes {
		if prefixEnvMatches(environ, p) {
			return true
		}
	}
	return false
}

// prefixWinProcs : processus Windows dont WINEPREFIX est le préfixe (ou un sous-chemin).
func prefixWinProcs(prefix string) []winProc {
	prefixes := prefixAliases(prefix)
	out := []winProc{}
	for _, pid := range procPIDs() {
		args := readCmdline(pid)
		if len(args) == 0 || !isWineProc(pid, args[0]) {
			continue
		}
		env, err := os.ReadFile(fmt.Sprintf("%s/%d/environ", procRoot, pid))
		if err != nil || !envMatchesAny(string(env), prefixes) {
			continue
		}
		out = append(out, winProc{pid: pid, path: args[0], name: winExeName(args[0]), system: isSystemWinProc(args[0])})
	}
	return out
}

// prefixServers : wineserver du préfixe (processus Unix, environ WINEPREFIX).
func prefixServers(prefix string) []int {
	prefixes := prefixAliases(prefix)
	out := []int{}
	for _, pid := range procPIDs() {
		comm, err := os.ReadFile(fmt.Sprintf("%s/%d/comm", procRoot, pid))
		if err != nil || strings.TrimSpace(string(comm)) != "wineserver" {
			continue
		}
		env, err := os.ReadFile(fmt.Sprintf("%s/%d/environ", procRoot, pid))
		if err == nil && envMatchesAny(string(env), prefixes) {
			out = append(out, pid)
		}
	}
	return out
}

// gameProcs : processus du jeu parmi ceux du préfixe (hors Wine/Proton).
func gameProcs(procs []winProc) []winProc {
	out := []winProc{}
	for _, p := range procs {
		if !p.system {
			out = append(out, p)
		}
	}
	return out
}

// procNames : noms triés et dédoublonnés, pour le journal.
func procNames(procs []winProc) string {
	seen := map[string]bool{}
	names := []string{}
	for _, p := range procs {
		if !seen[p.name] {
			seen[p.name] = true
			names = append(names, p.name)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// descendants : PID des descendants de root (enfants d'abord dans l'ordre de parcours).
func descendants(root int) []int {
	children := map[int][]int{}
	for _, pid := range procPIDs() {
		data, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", procRoot, pid))
		if err != nil {
			continue
		}
		// pid (comm) état ppid … : comm peut contenir espaces et parenthèses.
		s := string(data)
		i := strings.LastIndex(s, ")")
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) < 2 {
			continue
		}
		if ppid, err := strconv.Atoi(f[1]); err == nil {
			children[ppid] = append(children[ppid], pid)
		}
	}
	out := []int{}
	queue := []int{root}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, c := range children[p] {
			out = append(out, c)
			queue = append(queue, c)
		}
	}
	return out
}

// alivePID : le processus existe encore (zombie exclu).
func alivePID(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", procRoot, pid))
	if err != nil {
		return false
	}
	s := string(data)
	if i := strings.LastIndex(s, ")"); i >= 0 {
		if f := strings.Fields(s[i+1:]); len(f) > 0 && f[0] == "Z" {
			return false
		}
	}
	return true
}

// signalAll : signal à chaque PID encore vivant, sauf le lanceur lui-même.
func signalAll(pids []int, sig syscall.Signal) {
	self := os.Getpid()
	for _, pid := range pids {
		if pid != self && alivePID(pid) {
			_ = syscall.Kill(pid, sig)
		}
	}
}

// waitGone : attend (au plus d) que tous les PID aient disparu.
func waitGone(pids []int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		left := false
		for _, pid := range pids {
			if alivePID(pid) {
				left = true
				break
			}
		}
		if !left {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// stopPrefixProcs : arrêt des processus Windows et du wineserver du préfixe
// (SIGTERM, puis SIGKILL de ce qui reste). Rend les noms arrêtés.
func stopPrefixProcs(prefix string) string {
	procs := prefixWinProcs(prefix)
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.pid)
	}
	signalAll(pids, syscall.SIGTERM)
	if !waitGone(pids, 5*time.Second) {
		signalAll(pids, syscall.SIGKILL)
		waitGone(pids, 2*time.Second)
	}
	servers := prefixServers(prefix)
	signalAll(servers, syscall.SIGTERM)
	if !waitGone(servers, 3*time.Second) {
		signalAll(servers, syscall.SIGKILL)
	}
	return procNames(procs)
}

// stopGameChain : arrêt de la chaîne de la commande du jeu (umu-run, bwrap,
// pv-adverb…) si elle ne rend pas la main seule : SIGTERM, puis SIGKILL.
func stopGameChain(root int, done <-chan struct{}) {
	select {
	case <-done:
		return
	case <-time.After(10 * time.Second):
	}
	pids := descendants(root)
	signalAll(pids, syscall.SIGTERM)
	select {
	case <-done:
		return
	case <-time.After(5 * time.Second):
	}
	signalAll(descendants(root), syscall.SIGKILL)
}

// exitGraceSeconds : EXIT_GRACE (secondes), 0 = surveillance coupée.
func exitGraceSeconds() int {
	v := strings.TrimSpace(autorunVar("EXIT_GRACE", keyDefault["EXIT_GRACE"]))
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		ui.Warn("EXIT_GRACE=" + v + " ignoré : nombre de secondes attendu (défaut " + keyDefault["EXIT_GRACE"] + ")")
		n, _ = strconv.Atoi(keyDefault["EXIT_GRACE"])
	}
	return n
}

// endWatcher : surveillance de fin de partie pour la commande du jeu (root = son PID).
type endWatcher struct {
	prefix string
	grace  time.Duration
	root   int
	done   chan struct{} // fermé quand la commande du jeu est terminée
	stop   chan struct{} // fermé quand runGame n'a plus besoin de la surveillance
	usr1   chan os.Signal
}

// startEndWatcher : surveillance et réponse à --stop (SIGUSR1) pendant la partie.
// grace 0 : seul --stop agit.
func startEndWatcher(prefix string, grace time.Duration, root int, done chan struct{}) *endWatcher {
	w := &endWatcher{prefix: prefix, grace: grace, root: root, done: done, stop: make(chan struct{}),
		usr1: make(chan os.Signal, 1)}
	signal.Notify(w.usr1, syscall.SIGUSR1)
	go w.loop()
	return w
}

// finish : fin de la surveillance (le lanceur reprend la suite normale).
func (w *endWatcher) finish() {
	signal.Stop(w.usr1)
	close(w.stop)
}

func (w *endWatcher) loop() {
	tick := time.NewTicker(endPoll)
	defer tick.Stop()
	seen := false
	var emptySince time.Time
	for {
		select {
		case <-w.stop:
			return
		case <-w.usr1:
			ui.Rule("")
			ui.StatusLine(ui.Info, "Arrêt du jeu demandé (--stop)")
			w.shutdown()
			return
		case <-tick.C:
		}
		if w.grace <= 0 {
			continue
		}
		procs := prefixWinProcs(w.prefix)
		if len(gameProcs(procs)) > 0 {
			seen, emptySince = true, time.Time{}
			continue
		}
		if !seen || len(procs) == 0 && len(prefixServers(w.prefix)) == 0 {
			// Pas encore de jeu, ou préfixe déjà vide : la fin normale suit.
			continue
		}
		if emptySince.IsZero() {
			emptySince = time.Now()
			continue
		}
		if time.Since(emptySince) < w.grace {
			continue
		}
		ui.Rule("")
		ui.StatusLine(ui.Info, fmt.Sprintf("Jeu terminé, mais Wine ne s'arrête pas après %ds : arrêt des restes (%s)",
			int(w.grace/time.Second), procNames(procs)))
		w.shutdown()
		return
	}
}

// shutdown : arrêt du préfixe, puis de la chaîne de la commande du jeu si besoin.
func (w *endWatcher) shutdown() {
	if names := stopPrefixProcs(w.prefix); names != "" {
		ui.StatusLine(ui.OK, "Processus Wine arrêtés : "+names)
	}
	stopGameChain(w.root, w.done)
}

// ── --stop ──────────────────────────────────────────────────────────────

// stopPidFile : PID du lanceur d'un jeu en cours (écrit par runGame, lu par --stop).
func stopPidFile(name string) string {
	return filepath.Join(sessionDir(), name+".pid")
}

// writeStopPid : le lanceur de ce jeu répond à --stop.
func writeStopPid(name string) {
	_ = os.MkdirAll(sessionDir(), 0o755)
	chownToTarget(sessionDir())
	_ = os.WriteFile(stopPidFile(name), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644)
}

// removeStopPid : fin de la partie. Seulement le fichier de ce lanceur : un second
// lancement refusé (jeu déjà en cours) ne doit pas retirer celui du premier.
func removeStopPid(name string) {
	data, err := os.ReadFile(stopPidFile(name))
	if err == nil && strings.TrimSpace(string(data)) == strconv.Itoa(os.Getpid()) {
		_ = os.Remove(stopPidFile(name))
	}
}

// readStopPid : PID du lanceur de name s'il tourne encore (0 sinon ; fichier périmé retiré).
func readStopPid(name string) int {
	data, err := os.ReadFile(stopPidFile(name))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 || !alivePID(pid) || !isLauncherPID(pid) {
		_ = os.Remove(stopPidFile(name))
		return 0
	}
	return pid
}

// isLauncherPID : le processus est bien un wsquashfs-launcher (PID réutilisé sinon), reconnu à son
// argv[0], ou à son exécutable quand il est lancé par le nom court (argv[0] « ws »).
func isLauncherPID(pid int) bool {
	args := readCmdline(pid)
	return len(args) > 0 && (strings.Contains(filepath.Base(args[0]), "wsquashfs-launcher") || isLauncherExe(pid))
}

// runningStopGames : jeux en cours qui répondent à --stop, triés.
func runningStopGames() []string {
	files, _ := filepath.Glob(filepath.Join(sessionDir(), "*.pid"))
	out := []string{}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".pid")
		if readStopPid(name) != 0 {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// stopMain : --stop [jeu]. Sans jeu : le seul jeu en cours (erreur s'il y en a plusieurs).
func stopMain(args []string) int {
	games := runningStopGames()
	name := ""
	if len(args) > 0 {
		name = strings.TrimSuffix(filepath.Base(strings.TrimSuffix(args[0], "/")), ".wsquashfs")
	}
	switch {
	case name != "":
	case len(games) == 0:
		ui.Warn("Aucun jeu en cours")
		return 1
	case len(games) > 1:
		ui.Error("Plusieurs jeux en cours : " + strings.Join(games, ", ") + " (--stop <jeu>)")
		return 1
	default:
		name = games[0]
	}
	pid := readStopPid(name)
	if pid == 0 {
		ui.Warn("Pas de partie en cours pour " + name)
		return 1
	}
	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		ui.Error("Arrêt de " + name + " impossible : " + err.Error())
		return 1
	}
	ui.StatusLine(ui.OK, "Arrêt demandé : "+name)
	return 0
}
