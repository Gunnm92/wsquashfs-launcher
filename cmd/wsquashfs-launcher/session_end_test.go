package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"wsquashfs-launcher/internal/agent"
	"wsquashfs-launcher/internal/contracttest"
	"wsquashfs-launcher/internal/savesync"
)

// eventsManager : faux manager déclaré ; les événements reçus (contrôlés contre le contrat) arrivent sur le canal.
func eventsManager(t *testing.T) <-chan map[string]any {
	t.Helper()
	c := contracttest.Load(t)
	got := make(chan map[string]any, 8)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.CheckRequest(t, r.Method, r.URL.RequestURI(), r.Header, body)
		var ev map[string]any
		_ = json.Unmarshal(body, &ev)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok": true}`))
		got <- ev
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.Certificate().Raw)
	cfg := savesync.LoadConfig()
	cfg.Peers = []savesync.Peer{{Name: "manager", URL: srv.URL, Token: "jeton", Manager: true,
		Fingerprint: strings.ToUpper(hex.EncodeToString(sum[:]))}}
	if err := savesync.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return got
}

func nextEvent(t *testing.T, got <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case ev := <-got:
		return ev
	case <-time.After(10 * time.Second):
		t.Fatal("aucun événement reçu")
		return nil
	}
}

// TestSessionSignalHelper : processus de TestSignalReportsTheEnd, un lanceur dont le jeu tourne.
func TestSessionSignalHelper(t *testing.T) {
	cache := os.Getenv("SESSION_HELPER_CACHE")
	if cache == "" {
		t.Skip("lancé par TestSignalReportsTheEnd")
	}
	conf.cacheDir = cache
	launch.gameName = "Jeu"
	cleanupHook = cleanup
	installSignals()
	beginSession("Jeu", time.Now())
	select {}
}

// TestSignalReportsTheEnd : lanceur arrêté par un signal (session de streaming fermée) : la fin de la partie
// est signalée, sans code (ce n'est pas un plantage), et la session retirée.
func TestSignalReportsTheEnd(t *testing.T) {
	agentFixture(t)
	isolateSaves(t)
	got := eventsManager(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionSignalHelper$")
	cmd.Env = append(os.Environ(), "SESSION_HELPER_CACHE="+conf.cacheDir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	if ev := nextEvent(t, got); ev["event"] != "start" {
		t.Fatalf("premier événement : %v", ev)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	ev := nextEvent(t, got)
	if _, coded := ev["code"]; ev["event"] != "exit" || ev["game"] != "Jeu" || coded {
		t.Fatalf("fin de partie : %v", ev)
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 143 {
		t.Fatalf("code du lanceur : %d", code)
	}
	if _, err := os.Stat(filepath.Join(sessionDir(), "Jeu.json")); !os.IsNotExist(err) {
		t.Fatalf("session restée : %v", err)
	}
}

// TestEndIsReportedOnce : fin normale et signal en même temps : un seul événement.
func TestEndIsReportedOnce(t *testing.T) {
	agentFixture(t)
	isolateSaves(t)
	got := eventsManager(t)
	beginSession("Jeu", time.Now())
	nextEvent(t, got)
	code := 0
	reportGameEnd(&code)
	reportGameEnd(nil)
	if ev := nextEvent(t, got); ev["event"] != "exit" || ev["code"] != float64(0) {
		t.Fatalf("fin de partie : %v", ev)
	}
	select {
	case ev := <-got:
		t.Fatalf("second événement : %v", ev)
	case <-time.After(200 * time.Millisecond):
	}
}

// heldLock : verrou d'un jeu tenu comme par son lanceur ; le fermer vaut un arrêt brutal (le noyau ferme tout).
func heldLock(t *testing.T, game string) *os.File {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(conf.cacheDir, "locks"), 0o755)
	f, err := os.OpenFile(lockPath(gameKey(game)), os.O_CREATE|os.O_RDONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	return f
}

func watchedSessions(t *testing.T) <-chan agent.Playing {
	t.Helper()
	lost := make(chan agent.Playing, 8)
	w, err := newSessionWatch(func(p agent.Playing) { lost <- p })
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { w.run(); close(done) }()
	t.Cleanup(func() { w.close(); <-done })
	return lost
}

func expectNoLoss(t *testing.T, lost <-chan agent.Playing, why string) {
	t.Helper()
	select {
	case p := <-lost:
		t.Fatalf("%s : fin signalée à tort : %+v", why, p)
	case <-time.After(300 * time.Millisecond):
	}
}

// TestAgentSeesAKilledLauncher : lanceur tué (SIGKILL) : l'agent l'apprend du noyau et signale la fin ; une
// partie déjà en cours au démarrage de l'agent est suivie, une session orpheline est retirée en silence.
func TestAgentSeesAKilledLauncher(t *testing.T) {
	isolateSaves(t)
	launch.lockedGame = ""
	before, started := heldLock(t, "Avant"), time.Unix(1700000000, 0)
	writeSession("Avant", started)
	writeSession("Orpheline", started)
	lost := watchedSessions(t)
	expectNoLoss(t, lost, "démarrage de l'agent")
	if _, err := os.Stat(filepath.Join(sessionDir(), "Orpheline.json")); !os.IsNotExist(err) {
		t.Fatal("session orpheline restée")
	}
	after := heldLock(t, "Après")
	writeSession("Après", started)
	for range 5 { // manager qui relit l'état : le verrou est ouvert et refermé, le jeu tourne toujours
		if len(playingGames()) != 2 {
			t.Fatal("deux parties en cours attendues")
		}
	}
	expectNoLoss(t, lost, "jeux en cours")
	for name, f := range map[string]*os.File{"Avant": before, "Après": after} {
		_ = f.Close()
		select {
		case p := <-lost:
			if p.Game != name || p.Since != started.Unix() {
				t.Fatalf("partie perdue : %+v, attendu %s", p, name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s : fin jamais vue", name)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(sessionDir(), "*.json")); len(left) != 0 {
		t.Fatalf("sessions restées : %v", left)
	}
}

// TestAgentIgnoresANormalEnd : le lanceur a retiré sa session avant de rendre le verrou : il l'a signalée lui-même.
func TestAgentIgnoresANormalEnd(t *testing.T) {
	isolateSaves(t)
	launch.lockedGame = ""
	lost := watchedSessions(t)
	f := heldLock(t, "Jeu")
	writeSession("Jeu", time.Now())
	expectNoLoss(t, lost, "jeu lancé")
	removeSession("Jeu")
	_ = f.Close()
	expectNoLoss(t, lost, "fin normale")
}
