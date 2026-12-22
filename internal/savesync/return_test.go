package savesync

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"wsquashfs-launcher/internal/ui"
)

// fakeManager : manager en mémoire (routes de machine_api.py) : une partie par jeu.
type fakeManager struct {
	Peer
	calls  []string          // « MÉTHODE chemin jeu »
	saves  map[string][]byte // jeu → archive
	fps    map[string]string
	url    string // adresses annoncées par /v1/info
	public string
}

func newFakeManager(t *testing.T) *fakeManager {
	t.Helper()
	m := &fakeManager{saves: map[string][]byte{}, fps: map[string]string{}}
	srv, _, fp := countingServer(t, false)
	m.Peer = Peer{Name: "manager", URL: srv.URL, Token: "jeton", Fingerprint: strings.ToUpper(fp), Manager: true}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		game := r.URL.Query().Get("game")
		m.calls = append(m.calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+game))
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/info":
			reply(map[string]string{"host": "h", "version": "manager", "url": m.url, "public": m.public})
		case "GET /v1/saves/list":
			games := []map[string]any{}
			for g, data := range m.saves {
				games = append(games, map[string]any{"name": g, "fingerprint": m.fps[g], "size": len(data), "game_size": len(data)})
			}
			reply(map[string]any{"games": games})
		case "GET /v1/saves/tar":
			w.Header().Set("X-Wsq-Fingerprint", m.fps[game])
			w.Header().Set("X-Wsq-Profile", "deck")
			_, _ = w.Write(m.saves[game])
		case "PUT /v1/saves/tar":
			var b bytes.Buffer
			_, _ = b.ReadFrom(r.Body)
			m.saves[game], m.fps[game] = b.Bytes(), r.Header.Get("X-Wsq-Fingerprint")
			reply(map[string]string{"fingerprint": m.fps[game]})
		default:
			reply(map[string]bool{"ok": true})
		}
	})
	return m
}

// put : le manager a cette partie, faite sous un autre profil.
func (m *fakeManager) put(t *testing.T, game, text string) {
	t.Helper()
	users := t.TempDir()
	writeSave(t, users, "deck", text)
	target := Target{Name: game, Dir: users, game: true}
	files := target.Files()
	var b bytes.Buffer
	if _, err := target.WriteArchive(&b, files); err != nil {
		t.Fatal(err)
	}
	m.saves[game], m.fps[game] = b.Bytes(), target.Fingerprint(files)
}

func (m *fakeManager) called(prefix string) int {
	n := 0
	for _, c := range m.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

const saveRel = "AppData/Roaming/Jeu/save.dat"

func writeSave(t *testing.T, users, profile, text string) {
	t.Helper()
	p := filepath.Join(users, profile, filepath.FromSlash(saveRel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readSave(users, profile string) string {
	data, _ := os.ReadFile(filepath.Join(users, profile, filepath.FromSlash(saveRel)))
	return string(data)
}

// returnRig : synchro de cette machine, configuration avec le manager m, sorties capturées.
func returnRig(t *testing.T, m *fakeManager, auto bool) (*Syncer, *bytes.Buffer) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	cfg := LoadConfig()
	cfg.Peers, cfg.Auto = []Peer{m.Peer}, auto
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	oldWait, oldPause := returnWait, returnPause
	returnWait, returnPause = 300*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { returnWait, returnPause = oldWait, oldPause })
	var out bytes.Buffer
	t.Cleanup(ui.SetOutput(&out, &out))
	return New(Env{SavesDir: t.TempDir(), CacheDir: t.TempDir()}), &out
}

func usersOf(s *Syncer, game string) string {
	return filepath.Join(s.env.SavesDir, game, "pfx", "drive_c", "users")
}

// TestReceiveFirst : la partie du manager arrive dans le profil d'ici ; la sortie du jeu sans changement
// ne la renvoie pas.
func TestReceiveFirst(t *testing.T) {
	for name, profile := range map[string]string{"prefix créé par Wine": "", "prefix à créer par Proton": "steamuser"} {
		t.Run(name, func(t *testing.T) {
			m := newFakeManager(t)
			m.put(t, "jeu", "progression")
			s, out := returnRig(t, m, true)
			users := usersOf(s, "jeu")
			if profile == "" {
				if err := os.MkdirAll(filepath.Join(users, "steamuser", "Documents"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if !s.ReceiveFirst("jeu", users, profile) || readSave(users, "steamuser") != "progression" {
				t.Fatalf("partie non récupérée : %q ; %s", readSave(users, "steamuser"), out)
			}
			s.AutoAfterGame("jeu", false)
			if n := m.called("PUT"); n != 0 {
				t.Errorf("partie reçue renvoyée telle quelle (%d envoi)", n)
			}
			writeSave(t, users, "steamuser", "progression, suite")
			s.AutoAfterGame("jeu", false)
			if n := m.called("PUT"); n != 1 {
				t.Errorf("partie continuée : %d envoi(s), attendu 1", n)
			}
		})
	}
}

// TestReceiveFirstNothing : sans partie au manager, sans lui, ou sans synchro automatique, le jeu part
// de zéro et rien n'est laissé derrière.
func TestReceiveFirstNothing(t *testing.T) {
	m := newFakeManager(t)
	m.put(t, "autre", "x")
	s, _ := returnRig(t, m, true)
	users := usersOf(s, "jeu")
	if s.ReceiveFirst("jeu", users, "steamuser") || isDirPath(users) {
		t.Error("jeu inconnu du manager : quelque chose a été créé")
	}
	m.put(t, "jeu", "x")
	m.saves["jeu"] = []byte("illisible")
	if s.ReceiveFirst("jeu", users, "steamuser") || isDirPath(users) {
		t.Error("archive illisible : quelque chose a été gardé")
	}

	s, _ = returnRig(t, m, false)
	before := len(m.calls)
	if s.ReceiveFirst("jeu", users, "") || len(m.calls) != before {
		t.Error("synchro automatique inactive : le manager a été contacté")
	}

	down := newFakeManager(t)
	down.URL = closedURL(t)
	s, out := returnRig(t, down, true)
	if s.ReceiveFirst("jeu", usersOf(s, "jeu"), "steamuser") || !strings.Contains(out.String(), "Manager injoignable") {
		t.Errorf("manager injoignable : %s", out)
	}
}

// TestWakeRun : au réveil, une partie jamais envoyée part, une partie supprimée du manager ne revient
// pas, un jeu présent seulement au manager n'est pas copié, et les adresses du manager sont relues.
func TestWakeRun(t *testing.T) {
	m := newFakeManager(t)
	m.put(t, "ailleurs", "x")
	m.url, m.public = m.URL, "https://manager.example:8791"
	s, out := returnRig(t, m, true)
	writeSave(t, usersOf(s, "nouveau"), "steamuser", "jouée hors ligne")
	writeSave(t, usersOf(s, "supprime"), "steamuser", "déjà échangée")
	if err := SaveState(s.StateRoot(), PeerID(m.Peer), "supprime", "empreinte"); err != nil {
		t.Fatal(err)
	}
	if code := s.Run([]string{"wake"}); code != 0 {
		t.Fatalf("code %d : %s", code, out)
	}
	if !slices.Contains(m.calls, "PUT /v1/saves/tar nouveau") || m.called("PUT") != 1 {
		t.Errorf("envois : %v", m.calls)
	}
	if isDirPath(usersOf(s, "ailleurs")) {
		t.Error("jeu absent d'ici copié")
	}
	if p, _ := ManagerPeer(LoadConfig()); p.PublicURL != m.public || p.URL != m.URL || p.Token != "jeton" {
		t.Errorf("manager enregistré : %+v", p)
	}
	if m.called("POST /v1/events") != 0 {
		t.Error("annoncé alors que l'agent est arrêté")
	}

	// Le manager a avancé : la partie est reçue. Agent en marche : la machine s'annonce.
	m.put(t, "nouveau", "jouée ailleurs, plus loin")
	s.env.AgentRunning = func() bool { return true }
	fp := New(s.env).GameTarget("nouveau", usersOf(s, "nouveau"))
	if err := SaveState(s.StateRoot(), PeerID(m.Peer), "nouveau", fp.Fingerprint(fp.Files())); err != nil {
		t.Fatal(err)
	}
	s.Run([]string{"wake"})
	if m.called("POST /v1/events") != 1 {
		t.Errorf("annonces : %v", m.calls)
	}
}

// TestWakeRunWaitsForTheNetwork : le manager injoignable au réveil est réessayé, puis abandonné sans erreur.
func TestWakeRunWaitsForTheNetwork(t *testing.T) {
	m := newFakeManager(t)
	m.URL = closedURL(t)
	s, out := returnRig(t, m, true)
	start := time.Now()
	if code := s.Run([]string{"wake"}); code != 0 || !strings.Contains(out.String(), "Manager injoignable") {
		t.Errorf("code %d : %s", code, out)
	}
	if d := time.Since(start); d < 200*time.Millisecond || d > 5*time.Second {
		t.Errorf("abandon après %v", d)
	}

	s, _ = returnRig(t, newFakeManager(t), false)
	if code := s.Run([]string{"wake"}); code != 0 {
		t.Errorf("synchro automatique inactive : code %d", code)
	}
}

// TestRefreshManagerKeepsAddresses : un manager qui n'annonce pas d'adresse valide ne change rien.
func TestRefreshManagerKeepsAddresses(t *testing.T) {
	m := newFakeManager(t)
	m.PublicURL = "https://ancienne.example:8791"
	returnRig(t, m, true)
	cfg := LoadConfig()
	for _, private := range []string{"", "http://10.0.0.2:8790"} {
		if _, p := refreshManager(cfg, m.Peer, private, ""); p != m.Peer {
			t.Errorf("%q : %+v", private, p)
		}
	}
	if _, p := refreshManager(cfg, m.Peer, m.URL, ""); p.PublicURL != "" {
		t.Errorf("adresse publique effacée au manager, gardée ici : %+v", p)
	}
}

// TestWatchWake : une synchro par réveil, aucune à l'endormissement ni sans synchro automatique ; un bus
// perdu est rejoint, un logind absent dès le départ ne l'est pas.
func TestWatchWake(t *testing.T) {
	oldEvents, oldPause := sleepEvents, busPause
	t.Cleanup(func() { sleepEvents, busPause = oldEvents, oldPause })
	busPause = time.Millisecond
	for _, auto := range []bool{true, false} {
		s, _ := returnRig(t, newFakeManager(t), auto)
		dir := t.TempDir()
		exe := filepath.Join(dir, "lanceur")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\necho \"$@\" >> "+dir+"/appels\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		s.env.Exe = func() string { return exe }
		connections := 0
		done := make(chan struct{})
		sleepEvents = func() (<-chan bool, func(), error) {
			connections++
			if connections == 3 {
				close(done)
				select {} // troisième connexion : le test est fini
			}
			events := make(chan bool, 4)
			events <- true
			events <- false
			close(events) // bus perdu
			return events, func() {}, nil
		}
		go s.WatchWake()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("bus perdu : jamais rejoint")
		}
		want := ""
		if auto {
			want = strings.Repeat("--sync wake\n", 2)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "appels")); string(got) != want {
			t.Errorf("auto %v : appels %q", auto, got)
		}
	}
	s, _ := returnRig(t, newFakeManager(t), true)
	sleepEvents = func() (<-chan bool, func(), error) { return nil, nil, errors.New("logind absent") }
	s.WatchWake() // rend la main
}

// TestWatchLogind : vrai bus D-Bus privé, faux logind : seuls ses signaux comptent, et la perte du bus
// ferme le canal.
func TestWatchLogind(t *testing.T) {
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon absent")
	}
	addr := "unix:path=" + filepath.Join(t.TempDir(), "bus")
	daemon := exec.Command(bin, "--session", "--nofork", "--nopidfile", "--address="+addr)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	kill := func() {
		if !killed {
			killed = true
			_ = daemon.Process.Kill()
			_ = daemon.Wait()
		}
	}
	t.Cleanup(kill)
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", addr)
	var logind *dbus.Conn
	for range 100 {
		if logind, err = dbus.Connect(addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer logind.Close()
	if _, _, err := watchLogind(); err == nil {
		t.Fatal("logind absent accepté")
	}
	if _, err := logind.RequestName(logindName, 0); err != nil {
		t.Fatal(err)
	}
	events, stop, err := watchLogind()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	other, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	_ = other.Emit(logindPath, logindIface+"."+logindMember, false) // un autre programme : ignoré
	_ = logind.Emit(logindPath, logindIface+".SessionNew", "1")
	_ = logind.Emit(logindPath, logindIface+"."+logindMember, true)
	_ = logind.Emit(logindPath, logindIface+"."+logindMember, false)
	next := func() (bool, bool) {
		select {
		case v, open := <-events:
			return v, open
		case <-time.After(5 * time.Second):
			t.Fatal("aucun événement")
			return false, false
		}
	}
	if v, open := next(); !v || !open {
		t.Errorf("premier événement : %v %v, voulu l'endormissement", v, open)
	}
	if v, open := next(); v || !open {
		t.Errorf("second événement : %v %v, voulu le réveil", v, open)
	}
	kill()
	if _, open := next(); open {
		t.Error("bus perdu : canal encore ouvert")
	}
}
