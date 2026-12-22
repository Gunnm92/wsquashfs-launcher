package savesync

// Retour d'une machine (sortie de veille, agent démarré), sans minuterie ni interrogation.
//
// L'agent en marche (en mode Jeu, systemd le lance : --agent on) dort en attendant le signal
// PrepareForSleep de logind, public sur le bus système, et lance --sync wake (interne) à chaque réveil,
// si la synchro automatique est active.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/godbus/dbus/v5"

	"wsquashfs-launcher/internal/ui"
)

const (
	logindName   = "org.freedesktop.login1"
	logindIface  = "org.freedesktop.login1.Manager"
	logindPath   = "/org/freedesktop/login1"
	logindMember = "PrepareForSleep" // vrai avant la veille, faux au réveil
)

// Variables pour les tests.
var (
	returnWait  = time.Minute     // attente du manager : le Wi-Fi met quelques secondes à revenir
	returnPause = 3 * time.Second // entre deux essais
	busPause    = time.Minute     // avant de rejoindre un bus système perdu
	sleepEvents = watchLogind
)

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

// wakeRun : --sync wake, lancé par l'agent à la sortie de veille (WatchWake). Envoie au manager les parties
// qu'il n'a pas, reçoit les plus récentes, puis se termine. Un jeu en cours n'est pas touché. Le manager
// absent n'est pas une erreur.
func (s *Syncer) wakeRun(cfg Config) int {
	peer, ok := ManagerPeer(cfg)
	if !ok || !cfg.Auto {
		ui.Note("Synchro automatique inactive : rien à faire")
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

// watchLogind : événements de veille de logind (vrai : la machine s'endort ; faux : elle se réveille). Le
// canal se ferme si le bus est perdu. Erreur : pas de bus système, ou pas de logind.
func watchLogind() (<-chan bool, func(), error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, nil, fmt.Errorf("bus système injoignable : %w", err)
	}
	var owned bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, logindName).Store(&owned); err != nil || !owned {
		conn.Close()
		return nil, nil, errors.New("logind absent : cette machine n'annonce pas ses réveils")
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender(logindName), dbus.WithMatchObjectPath(logindPath),
		dbus.WithMatchInterface(logindIface), dbus.WithMatchMember(logindMember)); err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("abonnement aux réveils refusé : %w", err)
	}
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	events := make(chan bool, 8)
	go func() { // se termine avec la connexion : dbus ferme signals
		defer close(events)
		for sig := range signals {
			if sig.Name != logindIface+"."+logindMember || len(sig.Body) != 1 {
				continue
			}
			if asleep, ok := sig.Body[0].(bool); ok {
				select {
				case events <- asleep:
				default: // plusieurs réveils pendant une synchro : un seul rattrapage suffit
				}
			}
		}
	}()
	return events, func() { conn.Close() }, nil
}

// WatchWake : suit les réveils tant que l'agent tourne et lance une synchro à chacun, dans un autre
// processus : elle rend sa mémoire, et sa sortie va au journal de l'agent. Sans logind (conteneur),
// s'arrête après une ligne au journal ; bus perdu ensuite : rejoint quand il revient.
func (s *Syncer) WatchWake() {
	for followed := false; ; {
		events, stop, err := sleepEvents()
		switch {
		case err == nil:
			followed = true
			for asleep := range events {
				if !asleep {
					s.syncAfterWake()
				}
			}
			stop()
		case !followed:
			ui.Note("Sorties de veille non suivies : " + err.Error())
			return
		}
		time.Sleep(busPause)
	}
}

func (s *Syncer) syncAfterWake() {
	cfg := LoadConfig()
	if _, ok := ManagerPeer(cfg); !ok || !cfg.Auto || s.env.Exe == nil {
		return
	}
	cmd := exec.Command(s.env.Exe(), "--sync", "wake")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		ui.Warn("synchro à la sortie de veille : " + err.Error())
	}
}
