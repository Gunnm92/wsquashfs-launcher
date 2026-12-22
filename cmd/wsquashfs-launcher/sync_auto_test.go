package main

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wsquashfs-launcher/internal/savesync"
)

// managerBody : corps de PUT /v1/saves/manager valide (adresse, jeton et empreinte donnés).
func managerBody(t *testing.T, url, token, fp string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"name": "wsquashfs-manager", "url": url, "token": token, "fingerprint": fp,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// managersOf : pairs déclarés par le manager dans sync.json.
func managersOf(cfg savesync.Config) []savesync.Peer {
	var out []savesync.Peer
	for _, p := range cfg.Peers {
		if p.Manager {
			out = append(out, p)
		}
	}
	return out
}

// TestAgentManagerPut : PUT /v1/saves/manager refuse les entrées mal formées (400 avec détail),
// déclare le manager (200), le remplace au second appel sans toucher aux autres machines, et
// /v1/info donne son empreinte et l'état de la synchro automatique.
func TestAgentManagerPut(t *testing.T) {
	_, h, _ := agentFixture(t)
	const machine = "client-machine-01"
	fp := strings.Repeat("ab", 32)
	if rec := doSync(h, "GET", "/v1/info", machine, nil); rec.Code != http.StatusOK {
		t.Fatalf("info : code %d", rec.Code)
	} else {
		var info map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
			t.Fatal(err)
		}
		if info["manager"] != "" || info["auto"] != false {
			t.Errorf("sans manager : info %v", info)
		}
	}

	bad := map[string][]byte{
		"adresse en http":       managerBody(t, "http://10.0.0.2:8790", "manager-token", fp),
		"sans port":             managerBody(t, "https://10.0.0.2", "manager-token", fp),
		"avec un chemin":        managerBody(t, "https://10.0.0.2:8790/x", "manager-token", fp),
		"port hors plage":       managerBody(t, "https://10.0.0.2:99999", "manager-token", fp),
		"jeton vide":            managerBody(t, "https://10.0.0.2:8790", "", fp),
		"jeton avec espace":     managerBody(t, "https://10.0.0.2:8790", "a b", fp),
		"empreinte trop courte": managerBody(t, "https://10.0.0.2:8790", "manager-token", "abcd"),
		"empreinte non hex":     managerBody(t, "https://10.0.0.2:8790", "manager-token", strings.Repeat("g", 64)),
		"corps illisible":       []byte("pas du json"),
	}
	for name, body := range bad {
		rec := doSync(h, "PUT", "/v1/saves/manager", machine, body)
		if rec.Code != http.StatusBadRequest || detailOf(t, rec) == "" {
			t.Errorf("%s : code %d, attendu 400 avec détail", name, rec.Code)
		}
	}
	if rec := doSync(h, "PUT", "/v1/saves/manager", "", managerBody(t, "https://10.0.0.2:8790", "manager-token", fp)); rec.Code != http.StatusBadRequest {
		t.Errorf("sans en-tête X-Wsq-Machine : code %d, attendu 400", rec.Code)
	}
	if n := len(managersOf(savesync.LoadConfig())); n != 0 {
		t.Fatalf("entrées refusées : %d manager(s) déclaré(s)", n)
	}

	// Une machine associée à la main, qui ne doit pas être touchée par la déclaration.
	cfg := savesync.LoadConfig()
	cfg.Peers = []savesync.Peer{{Name: "steambox", URL: "https://10.0.0.3:8790", Token: "t", Fingerprint: strings.Repeat("CD", 32)}}
	if err := savesync.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	rec := doSync(h, "PUT", "/v1/saves/manager", machine, managerBody(t, "https://10.0.0.2:8790", "manager-token", fp))
	if rec.Code != http.StatusOK {
		t.Fatalf("déclaration : code %d (%s)", rec.Code, rec.Body.String())
	}
	var reply map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if reply["manager"] != strings.ToUpper(fp) || reply["auto"] != false {
		t.Errorf("réponse : %v", reply)
	}
	cfg = savesync.LoadConfig()
	mgr := managersOf(cfg)
	if len(mgr) != 1 || mgr[0].URL != "https://10.0.0.2:8790" || mgr[0].Token != "manager-token" || mgr[0].Fingerprint != strings.ToUpper(fp) {
		t.Fatalf("manager déclaré : %+v", mgr)
	}
	if len(cfg.Peers) != 2 {
		t.Errorf("machines : %+v, attendues la machine associée et le manager", cfg.Peers)
	}

	// Second appel : il remplace le manager, il n'y en a toujours qu'un.
	fp2 := strings.Repeat("ef", 32)
	if rec := doSync(h, "PUT", "/v1/saves/manager", machine, managerBody(t, "https://10.0.0.4:8790", "manager-token-2", fp2)); rec.Code != http.StatusOK {
		t.Fatalf("second appel : code %d", rec.Code)
	}
	cfg = savesync.LoadConfig()
	mgr = managersOf(cfg)
	if len(mgr) != 1 || mgr[0].URL != "https://10.0.0.4:8790" || mgr[0].Fingerprint != strings.ToUpper(fp2) {
		t.Fatalf("manager après remplacement : %+v", mgr)
	}
	if len(cfg.Peers) != 2 || cfg.Peers[0].Name != "steambox" {
		t.Errorf("machines après remplacement : %+v", cfg.Peers)
	}

	// /v1/info : empreinte du manager et état de la synchro automatique.
	cfg.Auto = true
	if err := savesync.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	rec = doSync(h, "GET", "/v1/info", machine, nil)
	var info map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info["manager"] != strings.ToUpper(fp2) || info["auto"] != true {
		t.Errorf("info : manager %v, auto %v", info["manager"], info["auto"])
	}
}

// TestSyncAutoRequiresManager : activer la synchro automatique sans manager déclaré est refusé ;
// avec un manager, elle s'active, et son état se lit dans --sync auto.
func TestSyncAutoRequiresManager(t *testing.T) {
	agentFixture(t)
	out, _ := capteUI(t)
	if _, err := savesync.AutoSet(savesync.LoadConfig(), true); err == nil || !strings.Contains(err.Error(), "aucun manager déclaré") {
		t.Fatalf("sans manager : erreur %v", err)
	}
	if rc := syncer().Run([]string{"auto"}); rc != 0 || !strings.Contains(out.String(), "aucun manager déclaré") {
		t.Fatalf("état sans manager : code %d, sortie %q", rc, out.String())
	}

	cfg := savesync.LoadConfig()
	cfg.Peers = []savesync.Peer{{Name: "wsquashfs-manager", URL: "https://10.0.0.2:8790", Token: "manager-token", Fingerprint: strings.Repeat("AB", 32), Manager: true}}
	if err := savesync.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := syncer().Run([]string{"auto", "on"}); rc != 0 || !savesync.LoadConfig().Auto {
		t.Fatalf("--sync auto on : code %d, active %v", rc, savesync.LoadConfig().Auto)
	}
	// Agent arrêté (aucun ne tourne pendant les tests) : activé quand même, avec un avertissement
	if !strings.Contains(out.String(), "wsquashfs-launcher --agent pour recevoir les parties du manager") {
		t.Errorf("sans agent : pas d'avertissement, sortie %q", out.String())
	}
	out.Reset()
	if rc := syncer().Run([]string{"auto", "on"}); rc != 0 || !strings.Contains(out.String(), "déjà activée") || !savesync.LoadConfig().Auto {
		t.Errorf("deuxième on : code %d, sortie %q", rc, out.String())
	}
	out.Reset()
	if rc := syncer().Run([]string{"auto"}); rc != 0 || !strings.Contains(out.String(), "wsquashfs-manager") || strings.Contains(out.String(), "inactive") {
		t.Errorf("état actif : code %d, sortie %q", rc, out.String())
	}
	out.Reset()
	if rc := syncer().Run([]string{"auto", "off"}); rc != 0 || savesync.LoadConfig().Auto {
		t.Fatalf("--sync auto off : code %d, active %v", rc, savesync.LoadConfig().Auto)
	}
	out.Reset()
	if rc := syncer().Run([]string{"auto", "off"}); rc != 0 || !strings.Contains(out.String(), "déjà désactivée") {
		t.Errorf("deuxième off : code %d, sortie %q", rc, out.String())
	}
	if strings.Contains(out.String(), "pour recevoir les parties du manager") {
		t.Errorf("désactivée : avertissement inutile, sortie %q", out.String())
	}
}

// autoManager : faux manager en TLS, qui reçoit les archives de PUT /v1/saves/tar comme le fait le
// manager réel (jeton et machine vérifiés).
type autoManager struct {
	puts     int      // archives reçues
	fps      []string // X-Wsq-Fingerprint de chaque envoi
	contents []string // X-Wsq-Content de chaque envoi
	meta     []string // « taille date » (X-Wsq-Size, X-Wsq-Newest) de chaque envoi
	body     []byte   // dernière archive
}

// newAutoManager : serveur de test et le pair qui le désigne (empreinte du certificat).
func newAutoManager(t *testing.T) (*autoManager, savesync.Peer) {
	t.Helper()
	m := &autoManager{}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/saves/tar", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer manager-token" || r.Header.Get("X-Wsq-Machine") != "client-machine-01" {
			writeDetail(w, http.StatusUnauthorized, "jeton refusé")
			return
		}
		if r.URL.Query().Get("game") != syncRigGame {
			writeDetail(w, http.StatusBadRequest, "jeu inattendu")
			return
		}
		m.puts++
		m.fps = append(m.fps, r.Header.Get("X-Wsq-Fingerprint"))
		m.contents = append(m.contents, r.Header.Get("X-Wsq-Content"))
		m.meta = append(m.meta, r.Header.Get("X-Wsq-Size")+" "+r.Header.Get("X-Wsq-Newest"))
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeDetail(w, http.StatusBadRequest, "corps illisible")
			return
		}
		m.body = body
		writeJSON(w, http.StatusOK, map[string]string{"fingerprint": "recu", "archived": "/backups/Game.tar.gz"})
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.Certificate().Raw)
	return m, savesync.Peer{
		Name:        "wsquashfs-manager",
		URL:         srv.URL,
		Token:       "manager-token",
		Fingerprint: strings.ToUpper(hex.EncodeToString(sum[:])),
		Manager:     true,
	}
}

// autoConfig : sync.json de cette machine (identifiant client-machine-01) avec les pairs et l'état donnés.
func autoConfig(t *testing.T, auto bool, peers ...savesync.Peer) {
	t.Helper()
	if err := savesync.SaveConfig(savesync.Config{ID: "client-machine-01", Peers: peers, Auto: auto}); err != nil {
		t.Fatal(err)
	}
}

// tarHas : vrai si l'archive tar.gz contient une entrée dont le nom contient file.
func tarHas(t *testing.T, body []byte, file string) bool {
	t.Helper()
	path := filepath.Join(t.TempDir(), "envoi.tar.gz")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("tar", "-tzf", path).CombinedOutput()
	if err != nil {
		t.Fatalf("archive illisible : %v (%s)", err, out)
	}
	return strings.Contains(string(out), file)
}

// TestAutoSyncAfterGame : à la sortie d'un jeu, la partie part au manager quand la synchro automatique
// est active, qu'elle a changé et que le manager répond. Rien sinon ; un manager injoignable ou
// refusant le certificat est signalé sans arrêter le lanceur.
func TestAutoSyncAfterGame(t *testing.T) {
	isolateSaves(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	syncGlobalsSaved(t)
	out, _ := capteUI(t)
	const game = syncRigGame
	users := filepath.Join(conf.savesDir, game, "pfx", "drive_c", "users")
	syncTestPopulate(t, users, "steamuser")
	target := syncer().GameTarget(game, users)
	m, peer := newAutoManager(t)

	// Premier lancement qui n'écrit qu'un journal (cas Layton) : pas de partie, rien n'est envoyé.
	logOnly := filepath.Join(conf.savesDir, "Journal", "pfx", "drive_c", "users")
	syncTestPut(t, filepath.Join(logOnly, "deck", "AppData", "Local", "Epic Games", "Logs", "EOSBootstrapper.log"),
		"journal", syncTestTime)
	autoConfig(t, true, peer)
	autoSyncAfterGame("Journal")
	if m.puts != 0 {
		t.Fatalf("copie sans partie : %d envoi(s), attendu 0", m.puts)
	}

	// Synchro automatique désactivée : rien n'est envoyé, même manager déclaré.
	autoConfig(t, false, peer)
	autoSyncAfterGame(game)
	if m.puts != 0 {
		t.Fatalf("désactivée : %d envoi(s)", m.puts)
	}

	// Activée : la partie part, avec son empreinte ; l'état est enregistré.
	autoConfig(t, true, peer)
	want := target.Fingerprint(target.Files())
	out.Reset()
	autoSyncAfterGame(game)
	if m.puts != 1 || m.fps[0] != want || m.contents[0] != target.Content(target.Files()) || m.contents[0] == "" {
		t.Fatalf("premier envoi : %d envoi(s), empreinte %v, attendue %s", m.puts, m.fps, want)
	}
	if !tarHas(t, m.body, "save1.sav") {
		t.Error("l'archive reçue ne contient pas la sauvegarde")
	}
	files := target.Files()
	if wantMeta := fmt.Sprintf("%d %d", savesync.SaveSize(files), savesync.NewestSave(files)); m.meta[0] != wantMeta {
		t.Errorf("taille et date envoyées : %q, attendu %q", m.meta[0], wantMeta)
	}
	if !strings.Contains(out.String(), "Partie envoyée au manager (/backups/Game.tar.gz)") {
		t.Errorf("sortie : %q", out.String())
	}
	if s := savesync.LoadState(syncer().StateRoot(), savesync.PeerID(peer), game).Fingerprint; s != want {
		t.Errorf("état enregistré %q, attendu %s", s, want)
	}

	// Partie inchangée depuis l'envoi : rien.
	autoSyncAfterGame(game)
	if m.puts != 1 {
		t.Errorf("partie inchangée : %d envoi(s), attendu 1", m.puts)
	}

	// Partie modifiée : nouvel envoi.
	syncTestPut(t, filepath.Join(users, "steamuser", "Documents", "Game", "save1.sav"), "nouvelle partie", syncTestTime.Add(2*time.Hour))
	autoSyncAfterGame(game)
	if m.puts != 2 {
		t.Errorf("partie modifiée : %d envoi(s), attendu 2", m.puts)
	}

	// Manager injoignable (port fermé) : une note, sans panique ni sortie.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	down := peer
	down.URL = "https://" + closed
	down.Fingerprint = strings.Repeat("AB", 32)
	autoConfig(t, true, down)
	syncTestPut(t, filepath.Join(users, "steamuser", "Documents", "Game", "save1.sav"), "encore", syncTestTime.Add(3*time.Hour))
	out.Reset()
	autoSyncAfterGame(game)
	if !strings.Contains(out.String(), "Manager injoignable : partie gardée ici") || m.puts != 2 {
		t.Errorf("injoignable : sortie %q, envois %d", out.String(), m.puts)
	}

	// Empreinte de certificat différente : échec signalé, rien envoyé.
	wrong := peer
	wrong.Fingerprint = strings.Repeat("0", 64)
	autoConfig(t, true, wrong)
	out.Reset()
	autoSyncAfterGame(game)
	if !strings.Contains(out.String(), "empreinte du certificat différente") || m.puts != 2 {
		t.Errorf("mauvais certificat : sortie %q, envois %d", out.String(), m.puts)
	}

	// Jeu dont les sauvegardes sont hors du prefix (SAVEFILES, lu au lancement) : jamais envoyé.
	autoConfig(t, true, peer)
	isolateState(t)
	launch.savefilesKey = "drive_c/game/save.dat"
	autoSyncAfterGame(game)
	if m.puts != 2 {
		t.Errorf("SAVEFILES : %d envoi(s), attendu 2", m.puts)
	}
}

// doManager : requête du manager au handler de l'agent (jeton du manager côté agent, identifiant mgrID).
func doManager(h http.Handler, method, target, machine string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer mgr-agent-token")
	req.Header.Set("X-Wsq-Machine", machine)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestManagerPushRecordedAsSent : le manager pousse la version la plus récente à cette machine (PUT
// /v1/saves/tar puis POST /v1/saves/state, sous son identifiant). La sortie suivante du jeu ne la
// renvoie pas au manager ; une partie modifiée ensuite part bien.
func TestManagerPushRecordedAsSent(t *testing.T) {
	r := newSyncRig(t)
	const mgrID = "mgr-machine-01"
	enrollMachine(t, mgrID, "wsquashfs-manager", "mgr-agent-token")
	m, peer := newAutoManager(t)

	// Le manager se déclare sur l'agent (PUT /v1/saves/manager), synchro automatique active.
	rec := doManager(r.h, "PUT", "/v1/saves/manager", mgrID, managerBody(t, peer.URL, "manager-token", peer.Fingerprint))
	if rec.Code != http.StatusOK {
		t.Fatalf("déclaration du manager : code %d (%s)", rec.Code, rec.Body.String())
	}
	cfg := savesync.LoadConfig()
	cfg.ID = "client-machine-01"
	cfg.Auto = true
	if err := savesync.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// Le manager pousse une archive (autre profil), puis confirme son empreinte.
	rec = doManager(r.h, "PUT", "/v1/saves/tar?game="+syncRigGame, mgrID, syncTestSaveArchive(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("réception : code %d (%s)", rec.Code, rec.Body.String())
	}
	var put struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil || put.Fingerprint == "" {
		t.Fatalf("réponse de réception : %s (%v)", rec.Body.String(), err)
	}
	state, _ := json.Marshal(map[string]string{"game": syncRigGame, "fingerprint": put.Fingerprint})
	if rec := doManager(r.h, "POST", "/v1/saves/state", mgrID, state); rec.Code != http.StatusOK {
		t.Fatalf("confirmation : code %d (%s)", rec.Code, rec.Body.String())
	}

	// Sortie du jeu : la version reçue du manager n'est pas renvoyée.
	out, _ := capteUI(t)
	autoSyncAfterGame(syncRigGame)
	if m.puts != 0 {
		t.Fatalf("version reçue du manager renvoyée : %d envoi(s), sortie %q", m.puts, out.String())
	}

	// Partie modifiée ensuite : elle part.
	syncTestPut(t, filepath.Join(r.users, "deck", "Documents", "Game", "save1.sav"), "partie jouée", syncTestTime.Add(time.Hour))
	autoSyncAfterGame(syncRigGame)
	if m.puts != 1 {
		t.Fatalf("partie modifiée : %d envoi(s), attendu 1, sortie %q", m.puts, out.String())
	}
}

// TestAgentManagerPutUI : l'adresse de l'interface (champ ui, facultatif) est gardée avec le
// manager pour --tray ; une adresse invalide refuse la déclaration.
func TestAgentManagerPutUI(t *testing.T) {
	_, h, _ := agentFixture(t)
	fp := strings.Repeat("ab", 32)
	body := func(ui string) []byte {
		b, _ := json.Marshal(map[string]string{"name": "wsquashfs-manager", "url": "https://10.0.0.2:8790",
			"token": "manager-token", "fingerprint": fp, "ui": ui})
		return b
	}
	if rec := doSync(h, "PUT", "/v1/saves/manager", "client-machine-01", body("ftp://x")); rec.Code != http.StatusBadRequest {
		t.Fatalf("ui invalide : code %d, attendu 400", rec.Code)
	}
	if rec := doSync(h, "PUT", "/v1/saves/manager", "client-machine-01", body("http://10.0.0.2:8765")); rec.Code != http.StatusOK {
		t.Fatalf("déclaration : code %d (%s)", rec.Code, rec.Body.String())
	}
	if mgr := managersOf(savesync.LoadConfig()); len(mgr) != 1 || mgr[0].UI != "http://10.0.0.2:8765" {
		t.Fatalf("manager déclaré : %+v", mgr)
	}
	// /v1/info rend l'adresse connue : le manager se redéclare si elle diffère de la sienne
	// (déclaration antérieure à l'icône, sans ui : entrée « Ouvrir le manager » absente).
	infoUI := func() any {
		var info map[string]any
		_ = json.Unmarshal(doSync(h, "GET", "/v1/info", "client-machine-01", nil).Body.Bytes(), &info)
		return info["manager_ui"]
	}
	if got := infoUI(); got != "http://10.0.0.2:8765" {
		t.Errorf("info manager_ui : %v", got)
	}
	if rec := doSync(h, "PUT", "/v1/saves/manager", "client-machine-01", body("")); rec.Code != http.StatusOK {
		t.Fatalf("déclaration sans ui : code %d", rec.Code)
	}
	if got := infoUI(); got != "" {
		t.Errorf("info manager_ui sans ui déclarée : %v, attendu \"\"", got)
	}
}

// TestAgentManagerPublic : l'adresse publique du manager est validée, gardée dans sync.json et rendue
// par /v1/info ; une déclaration sans elle l'efface.
func TestAgentManagerPublic(t *testing.T) {
	_, h, _ := agentFixture(t)
	const machine = "client-machine-01"
	put := func(public string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"name": "wsquashfs-manager", "url": "https://10.0.0.2:8790",
			"public": public, "token": "manager-token", "fingerprint": strings.Repeat("ab", 32)})
		return doSync(h, "PUT", "/v1/saves/manager", machine, body)
	}
	infoPublic := func() any {
		var info map[string]any
		_ = json.Unmarshal(doSync(h, "GET", "/v1/info", machine, nil).Body.Bytes(), &info)
		return info["manager_public"]
	}
	for _, bad := range []string{"http://manager.example:8791", "https://manager.example", "manager.example:8791", "https://manager.example:8791/x"} {
		if rec := put(bad); rec.Code != http.StatusBadRequest || !strings.Contains(detailOf(t, rec), "publique") {
			t.Errorf("%s : code %d (%s), attendu 400", bad, rec.Code, rec.Body.String())
		}
	}
	if n := len(managersOf(savesync.LoadConfig())); n != 0 {
		t.Fatalf("adresses refusées : %d manager(s) déclaré(s)", n)
	}
	for _, public := range []string{"https://manager.example:8791", ""} {
		if rec := put(public); rec.Code != http.StatusOK {
			t.Fatalf("%q : code %d (%s)", public, rec.Code, rec.Body.String())
		}
		mgr := managersOf(savesync.LoadConfig())
		if len(mgr) != 1 || mgr[0].URL != "https://10.0.0.2:8790" || mgr[0].PublicURL != public {
			t.Errorf("manager déclaré : %+v, adresse publique attendue %q", mgr, public)
		}
		if got := infoPublic(); got != public {
			t.Errorf("info manager_public : %v, attendu %q", got, public)
		}
	}
}
