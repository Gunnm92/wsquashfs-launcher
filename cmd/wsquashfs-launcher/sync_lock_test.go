package main

// Verrou du jeu pendant un transfert de sauvegardes (TASK-013) : une machine qui s'endort au
// milieu ne doit pas empêcher de lancer le jeu.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wsquashfs-launcher/internal/savesync"
)

// gameIsFree : le verrou du jeu peut être pris, comme au lancement.
func gameIsFree(name string) bool {
	lock, ok := lockIdleGame(name)
	if lock != nil {
		lock.Close()
	}
	return ok
}

// waitReceiving : attend que l'agent écrive l'archive reçue (son premier contrôle du verrou est passé).
func waitReceiving(t *testing.T) {
	t.Helper()
	for range 100 {
		for _, dir := range []string{syncer().TempDir(), os.TempDir()} {
			if got, _ := filepath.Glob(filepath.Join(dir, "wsq-recu-*")); len(got) > 0 {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("l'agent n'a pas commencé à recevoir l'archive")
}

// probeWriter : réponse HTTP qui relève l'état du verrou au premier octet envoyé.
type probeWriter struct {
	*httptest.ResponseRecorder
	free *bool
}

func (w probeWriter) Write(p []byte) (int, error) {
	if w.free != nil {
		*w.free = gameIsFree(syncRigGame)
	}
	return w.ResponseRecorder.Write(p)
}

func TestSavesGetReleasesGameWhileSending(t *testing.T) {
	r := newSyncRig(t)
	free := false
	req := httptest.NewRequest(http.MethodGet, "/v1/saves/tar?game="+syncRigGame, nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-Wsq-Machine", "client-machine-01")
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(probeWriter{rec, &free}, req)
	if rec.Code != http.StatusOK || !free {
		t.Errorf("code %d, jeu libre pendant l'envoi : %v", rec.Code, free)
	}
}

func TestSavesPutReleasesGameWhileReceiving(t *testing.T) {
	r := newSyncRig(t)
	free := false
	body := &slowBody{data: syncTestSaveArchive(t), pause: func() { waitReceiving(t); free = gameIsFree(syncRigGame) }}
	resp, err := r.client.Do(http.MethodPut, "/v1/saves/tar", url.Values{"game": {syncRigGame}}, body, map[string]string{"X-Wsq-Profile": "deck"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !free {
		t.Error("jeu verrouillé pendant la réception")
	}
}

// Jeu lancé pendant la réception : 409, et ses sauvegardes ne sont pas remplacées.
func TestSavesPutRefusedWhenGameStartsMeanwhile(t *testing.T) {
	r := newSyncRig(t)
	before := saveFingerprint(r.users, savesync.CollectSaveFiles(r.users))
	body := &slowBody{data: syncTestSaveArchive(t), pause: func() {
		waitReceiving(t)
		lock, ok := lockIdleGame(syncRigGame)
		if !ok || lock == nil {
			t.Error("verrou impossible à prendre pendant la réception")
			return
		}
		t.Cleanup(func() { lock.Close() })
	}}
	resp, err := r.client.Do(http.MethodPut, "/v1/saves/tar", url.Values{"game": {syncRigGame}}, body, map[string]string{"X-Wsq-Profile": "deck"})
	if err == nil {
		resp.Body.Close()
		t.Error("archive acceptée pendant une partie")
	}
	if after := saveFingerprint(r.users, savesync.CollectSaveFiles(r.users)); after != before {
		t.Error("sauvegardes remplacées pendant une partie")
	}
}
