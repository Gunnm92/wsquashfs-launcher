package steam

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Session : le Steam en cours, avec de quoi le relancer comme il l'a été.
type Session struct {
	PID       int
	Args      []string // arguments donnés à Steam
	Env       []string // variables d'avant son script de démarrage
	ManagedBy string   // programme qui a ouvert Steam comme un jeu et reprend la main ensuite : pas de relance ici
}

// frontends : programmes qui ouvrent Steam comme un jeu (nom du processus, tronqué à 15 caractères).
var frontends = map[string]string{
	"emulationstation": "EmulationStation", "emulationstatio": "EmulationStation", "es-de": "ES-DE",
	"moonshine": "Moonshine", "sunshine": "Sunshine",
}

func (c Client) read(pid int, name string) string {
	data, _ := os.ReadFile(filepath.Join(c.Proc, strconv.Itoa(pid), name))
	return string(data)
}

func (c Client) list(pid int, name string) []string {
	text := strings.TrimRight(c.read(pid, name), "\x00")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\x00")
}

func (c Client) comm(pid int) string { return strings.TrimSpace(c.read(pid, "comm")) }

// parent : père du processus (champ 4 de stat, après le nom entre parenthèses), 0 si inconnu.
func (c Client) parent(pid int) int {
	stat := c.read(pid, "stat")
	fields := strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
	if len(fields) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(fields[1])
	return n
}

func (c Client) pids() []int {
	entries, _ := os.ReadDir(c.Proc)
	var out []int
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			out = append(out, pid)
		}
	}
	return out
}

// Running : un processus de Steam tourne (démarrage et fermeture compris).
func (c Client) Running() bool {
	return slices.ContainsFunc(c.pids(), func(pid int) bool {
		switch c.comm(pid) {
		case "steam", "steam.sh", "steamwebhelper":
			return true
		}
		return false
	})
}

// GameRunning : un jeu lancé par Steam tourne (son processus « reaper SteamLaunch »).
func (c Client) GameRunning() bool {
	return slices.ContainsFunc(c.pids(), func(pid int) bool {
		return c.comm(pid) == "reaper" && slices.Contains(c.list(pid, "cmdline"), "SteamLaunch")
	})
}

// Session : le Steam en cours ; faux s'il n'y en a pas.
func (c Client) Session() (Session, bool) {
	main := 0
	for _, pid := range c.pids() {
		if c.comm(pid) == "steam" {
			if args := c.list(pid, "cmdline"); len(args) > 0 && filepath.Base(args[0]) == "steam" {
				main = pid
				break
			}
		}
	}
	if main == 0 {
		return Session{}, false
	}
	s := Session{PID: main, Args: ownArgs(c.list(main, "cmdline")[1:]), Env: ownEnv(c.list(main, "environ"))}
	script := false
	for pid, n := c.parent(main), 0; pid > 1 && n < 64; pid, n = c.parent(pid), n+1 {
		if name := frontends[c.comm(pid)]; name != "" && s.ManagedBy == "" {
			s.ManagedBy = name
		}
		args := c.list(pid, "cmdline")
		i := slices.IndexFunc(args, func(a string) bool { return filepath.Base(a) == "steam.sh" })
		if i >= 0 && i < 2 && !script {
			script = true
			s.Args, s.Env = args[i+1:], c.list(pid, "environ")
		}
	}
	return s, true
}

// ownArgs : arguments de Steam sans ceux que ses propres scripts ajoutent.
func ownArgs(args []string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-child-update-ui-socket":
			i++ // sa valeur
		case a == "-srt-logger-opened", strings.HasPrefix(a, "-child-update-ui"):
		default:
			out = append(out, a)
		}
	}
	return out
}

// ownEnv : variables de Steam, sans celles que son script ajoute ; celles qu'il met de côté (SYSTEM_*)
// reprennent leur place.
func ownEnv(env []string) []string {
	saved := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			saved[k] = v
		}
	}
	out := []string{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "STEAM_RUNTIME", "STEAM_RUNTIME_LIBRARY_PATH", "STEAM_ZENITY", "LD_PRELOAD", "SYSTEM_PATH", "SYSTEM_LD_LIBRARY_PATH":
			continue
		case "PATH", "LD_LIBRARY_PATH":
			before, ok := saved["SYSTEM_"+k]
			if (ok || k == "LD_LIBRARY_PATH") && before == "" {
				continue
			}
			if ok {
				kv = k + "=" + before
			}
		}
		out = append(out, kv)
	}
	return out
}

// script : script de démarrage de Steam dans son dossier.
func (c Client) script() (string, error) {
	root, ok := c.root()
	if !ok {
		return "", ErrAbsent
	}
	path := filepath.Join(root, "steam.sh")
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return "", errors.New("script de démarrage de Steam introuvable")
	}
	return path, nil
}

// Close demande à Steam de se fermer (« steam -shutdown ») et attend sa fin ; à mi-délai, SIGTERM, que
// Steam traite comme une fermeture normale. Jamais d'arrêt forcé.
func (c Client) Close(ctx context.Context, s Session, wait time.Duration) error {
	path, err := c.script()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-shutdown")
	cmd.Env, cmd.Dir = s.Env, c.Home
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	half := time.After(wait / 2)
	for c.Running() {
		select {
		case <-ctx.Done():
			return errors.New("fermeture de Steam trop longue")
		case <-half:
			if c.Terminate != nil && c.comm(s.PID) == "steam" { // pas un autre processus qui aurait repris ce PID
				c.Terminate(s.PID)
			}
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil
}

// Start relance Steam comme il l'avait été, hors du processus appelant ; dans sa propre unité quand
// systemd gère la session, sinon l'arrêt de l'agent fermerait Steam.
func (c Client) Start(s Session) error {
	path, err := c.script()
	if err != nil {
		return err
	}
	argv := append([]string{path}, s.Args...)
	if run, err := exec.LookPath("systemd-run"); err == nil && systemdUser(s.Env) {
		argv = append([]string{run, "--user", "--scope", "--collect", "--quiet", "--"}, argv...)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Dir = s.Env, c.Home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// systemdUser : la session de ces variables a son gestionnaire systemd.
func systemdUser(env []string) bool {
	for _, kv := range env {
		if dir, ok := strings.CutPrefix(kv, "XDG_RUNTIME_DIR="); ok && dir != "" {
			_, err := os.Stat(filepath.Join(dir, "systemd", "private"))
			return err == nil
		}
	}
	return false
}
