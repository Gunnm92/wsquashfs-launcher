package savesync

// Retour d'une machine (sortie de veille, agent démarré), sans processus résident ni minuterie.
//
// --sync wake on installe une unité systemd du système, lancée par la sortie de veille : elle exécute
// --sync wake run sous l'utilisateur, qui synchronise avec le manager puis se termine. L'unité est
// celle du système et non de l'utilisateur : suspend.target n'existe pas dans systemd --user.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"wsquashfs-launcher/internal/systemd"
	"wsquashfs-launcher/internal/ui"
)

const (
	wakeUsage = "wsquashfs-launcher --sync wake [on | off]"
	wakeUnit  = "wsquashfs-wake.service"
	// sleepTargets : atteintes au réveil, quand le service de veille s'est terminé.
	sleepTargets = "suspend.target hibernate.target hybrid-sleep.target suspend-then-hibernate.target"
)

// Variables pour les tests.
var (
	returnWait  = time.Minute     // attente du manager : le Wi-Fi met quelques secondes à revenir
	returnPause = 3 * time.Second // entre deux essais
	wakeUnitDir = "/etc/systemd/system"
	systemdRun  = "/run/systemd/system"
	asRoot      = func(args ...string) error { // demande le mot de passe au terminal
		cmd := exec.Command("sudo", args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
)

func wakeUnitPath() string { return filepath.Join(wakeUnitDir, wakeUnit) }

// retryUnreachable : répète fn tant que la machine est injoignable, returnWait au plus.
func retryUnreachable(fn func() error) error {
	deadline := time.Now().Add(returnWait)
	for {
		err := fn()
		if err == nil || !IsUnreachable(err) || time.Now().Add(returnPause).After(deadline) {
			return err
		}
		time.Sleep(returnPause)
	}
}

// AnnounceOnline : dit une fois au manager déclaré que cette machine est de retour (POST /v1/events,
// `online`) : il la met à jour par son agent. Silencieux ; attend le réseau returnWait au plus.
func (s *Syncer) AnnounceOnline() {
	cfg := LoadConfig()
	peer, ok := ManagerPeer(cfg)
	if !ok {
		return
	}
	body, err := json.Marshal(map[string]any{"event": "online", "at": time.Now().Unix()})
	if err != nil {
		return
	}
	client := s.NewClient(peer, cfg.ID)
	_ = retryUnreachable(func() error {
		resp, err := client.raw(client.http, http.MethodPost, "/v1/events", nil, bytes.NewReader(body),
			map[string]string{"Content-Type": "application/json"})
		if err == nil {
			resp.Body.Close()
		}
		return err
	})
}

// managerAddresses : adresses que le manager annonce de lui-même (GET /v1/info) ; vides s'il ne les donne pas.
func (c *Client) managerAddresses() (private, public string, err error) {
	resp, err := c.Do(http.MethodGet, "/v1/info", nil, nil, nil)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var v struct{ URL, Public string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil {
		return "", "", fmt.Errorf("%s : réponse illisible", c.label())
	}
	return v.URL, v.Public, nil
}

// refreshManager : garde les adresses annoncées par le manager (certificat vérifié) si elles ont changé.
func refreshManager(cfg Config, peer Peer, private, public string) (Config, Peer) {
	next := peer
	u, err := ManagerURL(private)
	if err != nil {
		return cfg, peer // manager sans adresse réglée, ou plus ancien : rien ne change
	}
	next.URL, next.PublicURL = u, ""
	if p, err := ManagerURL(public); err == nil {
		next.PublicURL = p
	}
	if next == peer {
		return cfg, peer
	}
	updated, err := UpdateConfig(func(c Config) (Config, error) {
		for i, p := range c.Peers {
			if p.Manager && p.Fingerprint == peer.Fingerprint {
				c.Peers[i].URL, c.Peers[i].PublicURL = next.URL, next.PublicURL
			}
		}
		return c, nil
	})
	if err != nil {
		return cfg, peer
	}
	return updated, next
}

// wakeRun : --sync wake run, lancé par l'unité à la sortie de veille. Envoie au manager les parties
// qu'il n'a pas, reçoit les plus récentes, puis se termine. Un jeu en cours n'est pas touché. Le manager
// absent n'est pas une erreur.
func (s *Syncer) wakeRun(cfg Config) int {
	peer, ok := ManagerPeer(cfg)
	if !ok || !cfg.Auto {
		ui.Note("Synchro automatique inactive : rien à faire (wsquashfs-launcher --sync auto on)")
		return 0
	}
	client := s.NewClient(peer, cfg.ID)
	var private, public string
	err := retryUnreachable(func() (err error) {
		private, public, err = client.managerAddresses()
		return err
	})
	if IsUnreachable(err) {
		ui.Note("Manager injoignable : parties gardées ici, prochain essai à la fin d'un jeu ou au prochain réveil")
		return 0
	}
	if err != nil {
		return fail(err.Error())
	}
	cfg, peer = refreshManager(cfg, peer, private, public)
	cfg.Peers = []Peer{peer}
	code := s.syncRun(cfg, "", syncOptions{sendNew: true})
	if s.env.AgentRunning != nil && s.env.AgentRunning() {
		s.AnnounceOnline() // actions reportées pour cette machine (renommages, désinstallations)
	}
	return code
}

// wakeUnitText : contenu de l'unité pour cet utilisateur et ce lanceur.
func wakeUnitText(username, exe string) string {
	var env strings.Builder
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		if v := os.Getenv(k); v != "" {
			env.WriteString("Environment=" + systemd.Env(k, v) + "\n")
		}
	}
	return "[Unit]\n" +
		"Description=wsquashfs-launcher : synchro des sauvegardes à la sortie de veille\n" +
		"After=" + sleepTargets + "\n" +
		"\n[Service]\n" +
		"Type=oneshot\n" +
		"User=" + username + "\n" +
		env.String() +
		"ExecStart=" + systemd.Exec(exe) + " --sync wake run\n" +
		"TimeoutStartSec=30min\n" +
		"Nice=10\n" +
		"IOSchedulingClass=idle\n" +
		"\n[Install]\n" +
		"WantedBy=" + sleepTargets + "\n"
}

// wakeCmd : --sync wake [on | off | run].
func (s *Syncer) wakeCmd(cfg Config, args []string) int {
	if len(args) == 1 && args[0] == "run" {
		return s.wakeRun(cfg)
	}
	ui.Title("Synchro à la sortie de veille", "avec le manager")
	_, err := os.Stat(wakeUnitPath())
	installed := err == nil
	switch {
	case len(args) == 0:
		state := "inactive"
		if installed {
			state = "active"
		}
		ui.KV(2, ui.Pair{"État", state})
		if !installed {
			ui.Note("Activer : wsquashfs-launcher --sync wake on")
		} else if !cfg.Auto {
			ui.Note("Sans effet tant que la synchro automatique est inactive : wsquashfs-launcher --sync auto on")
		}
		return 0
	case len(args) == 1 && args[0] == "on":
		return s.wakeOn(cfg)
	case len(args) == 1 && args[0] == "off":
		if !installed {
			ui.StatusLine(ui.Skip, "Synchro au réveil déjà inactive")
			return 0
		}
		return wakeOff()
	}
	return usage(wakeUsage)
}

func (s *Syncer) wakeOn(cfg Config) int {
	if _, ok := ManagerPeer(cfg); !ok || !cfg.Auto {
		return fail("synchro automatique inactive : wsquashfs-launcher --sync auto on d'abord")
	}
	if _, err := os.Stat(systemdRun); err != nil {
		return fail("pas de systemd sur cette machine : synchro au réveil impossible")
	}
	u, err := user.Current()
	if err != nil {
		return fail("utilisateur inconnu : " + err.Error())
	}
	if u.Uid == "0" {
		return fail("à lancer sans sudo : le mot de passe est demandé au besoin")
	}
	if s.env.Exe == nil || s.env.Exe() == "" {
		return fail("chemin du lanceur inconnu")
	}
	tmp, err := os.CreateTemp("", "wsq-wake.")
	if err != nil {
		return fail("fichier temporaire impossible : " + err.Error())
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(wakeUnitText(u.Username, s.env.Exe()))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fail("fichier temporaire impossible : " + err.Error())
	}
	ui.StatusLine(ui.Info, "Unité du système : mot de passe administrateur demandé si besoin")
	if err := asRoot("install", "-m", "644", tmp.Name(), wakeUnitPath()); err != nil {
		return fail("unité non installée : " + err.Error())
	}
	if err := asRoot("systemctl", "daemon-reload"); err == nil {
		err = asRoot("systemctl", "enable", wakeUnit)
		if err == nil {
			ui.StatusLine(ui.OK, "Synchro au réveil activée : "+wakeUnitPath())
			ui.Note("Rien ne reste en marche ; journal : journalctl -u " + wakeUnit)
			return 0
		}
	}
	_ = asRoot("rm", "-f", wakeUnitPath())
	_ = asRoot("systemctl", "daemon-reload")
	return fail("unité refusée par systemd : retirée")
}

func wakeOff() int {
	if err := asRoot("systemctl", "disable", wakeUnit); err != nil {
		return fail("systemctl disable : " + err.Error())
	}
	if err := asRoot("rm", "-f", wakeUnitPath()); err != nil {
		return fail("unité non retirée : " + err.Error())
	}
	_ = asRoot("systemctl", "daemon-reload")
	ui.StatusLine(ui.OK, "Synchro au réveil désactivée")
	return 0
}
