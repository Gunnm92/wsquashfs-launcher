package agent

// Tests de l'installation des images (games.go, routes /v1/games/*) : détection du dossier,
// règle HOME, envoi reprenable (PUT, commit), suppression. Appels directs au handler de l'agent
// (agentFixture, comme agent_test.go) ; HOME et XDG_CONFIG_HOME isolés dans t.TempDir().

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"wsquashfs-launcher/internal/savesync"
)

// gamesRig : agent de test (HOME isolé, roms/ avec une image), cacheDir et savesDir isolés.
type gamesRig struct {
	t    *testing.T
	s    *service
	h    http.Handler
	home string // HOME (liens résolus)
}

func newGamesRig(t *testing.T) *gamesRig {
	t.Helper()
	s, h, _ := agentFixture(t)
	isolateState(t)
	home, err := filepath.EvalSymlinks(os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	return &gamesRig{t: t, s: s, h: h, home: home}
}

// req : requête directe au handler, jeton valide.
func (g *gamesRig) req(method, target string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	g.h.ServeHTTP(rec, req)
	return rec
}

// config : écrit les dossiers roms et le dossier choisi dans agent.json, agent en marche.
func (g *gamesRig) config(roms []string, gamesDir string) {
	g.t.Helper()
	cfg := loadConfig()
	cfg.Roms, cfg.GamesDir = roms, gamesDir
	if err := saveConfig(cfg); err != nil {
		g.t.Fatal(err)
	}
}

// setDir : crée le dossier sous roms/ et le choisit (POST /v1/games/dir), 200 attendu.
func (g *gamesRig) setDir(rel string) string {
	g.t.Helper()
	dir := filepath.Join(g.home, "roms", rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		g.t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"dir": dir})
	rec := g.req("POST", "/v1/games/dir", body, nil)
	if rec.Code != http.StatusOK {
		g.t.Fatalf("POST /v1/games/dir %s : %d %s", dir, rec.Code, rec.Body.String())
	}
	return dir
}

// putPart : PUT d'un morceau (offset, taille totale annoncée).
func (g *gamesRig) putPart(name string, offset, total int64, body []byte) *httptest.ResponseRecorder {
	target := "/v1/games/file?name=" + url.QueryEscape(name) + "&offset=" + strconv.FormatInt(offset, 10)
	return g.req("PUT", target, body, map[string]string{"X-Wsq-Total-Size": strconv.FormatInt(total, 10)})
}

func (g *gamesRig) commit(name string, size int64, sum string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"name": name, "size": size, "sha256": sum})
	return g.req("POST", "/v1/games/commit", body, nil)
}

func decodeGames(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("réponse illisible : %s (%v)", rec.Body.String(), err)
	}
	return v
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// mkImages : dossier (créé) avec n images .wsquashfs vides, directement dedans.
func mkImages(t *testing.T, dir string, n int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, "jeu"+strings.Repeat("x", i)+".wsquashfs")
		if err := os.WriteFile(p, []byte("hsqs"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetectGamesDir(t *testing.T) {
	// images : dossiers sous roms/ et leur nombre d'images ; want : relatif à roms/.
	cases := []struct {
		name   string
		images map[string]int
		want   string
	}{
		{"le dossier le plus garni gagne", map[string]int{"a": 2, "b": 3}, "b"},
		{"égalité : ordre alphabétique", map[string]int{"b": 1, "a": 1}, "a"},
		{"images dans le dossier roms lui-même", map[string]int{"": 2, "a": 1}, ""},
		{"aucune image : win", map[string]int{"psx": 0, "win": 0}, "win"},
		{"aucune image ni win : le dossier roms", map[string]int{"psx": 0}, ""},
		{"dossier caché ignoré", map[string]int{".cache/x": 5, "visible": 1}, "visible"},
		{"3 niveaux au plus", map[string]int{"a/b/c/d": 5, "a/b/c": 1}, "a/b/c"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			roms := realTempDir(t)
			for d, n := range c.images {
				mkImages(t, filepath.Join(roms, d), n)
			}
			if got := detectGamesDir([]string{roms}); got != filepath.Join(roms, c.want) {
				t.Errorf("détecté %s", got)
			}
		})
	}
	t.Run("lien symbolique non suivi, sauf le dossier roms", func(t *testing.T) {
		roms, outside := realTempDir(t), realTempDir(t)
		mkImages(t, outside, 5)
		mkImages(t, filepath.Join(roms, "reel"), 1)
		link := filepath.Join(realTempDir(t), "roms")
		for target, l := range map[string]string{outside: filepath.Join(roms, "lien"), roms: link} {
			if err := os.Symlink(target, l); err != nil {
				t.Fatal(err)
			}
		}
		if got := detectGamesDir([]string{link}); got != filepath.Join(roms, "reel") {
			t.Errorf("détecté %s", got)
		}
	})
	t.Run("dossier roms absent ou racine du système : rien", func(t *testing.T) {
		if got := detectGamesDir([]string{"/", filepath.Join(t.TempDir(), "absent")}); got != "" {
			t.Errorf("détecté %s", got)
		}
	})
}

// realTempDir : dossier temporaire, liens résolus.
func realTempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestGamesDirPost(t *testing.T) {
	g := newGamesRig(t)
	sub := g.setDir("Jeux")
	cfg := loadConfig()
	if cfg.GamesDir != sub {
		t.Errorf("choix non persisté : %q, attendu %q", cfg.GamesDir, sub)
	}
	rec := g.req("GET", "/v1/info", nil, nil)
	info := decodeGames(t, rec)
	if info["games_dir"] != sub || info["games_dir_set"] != true {
		t.Errorf("/v1/info : %v", info)
	}

	outside := t.TempDir()
	link := filepath.Join(g.home, "roms", "lien")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	homeDir := filepath.Join(g.home, "Games") // sous HOME, mais pas dans un dossier roms
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/usr/local", outside, link, g.home, homeDir, "Relatif"} {
		body, _ := json.Marshal(map[string]string{"dir": dir})
		if rec := g.req("POST", "/v1/games/dir", body, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("POST %q : code %d, attendu 400 (%s)", dir, rec.Code, rec.Body.String())
		}
	}
	// Refus : le choix précédent reste en place.
	if cfg := loadConfig(); cfg.GamesDir != sub {
		t.Errorf("choix modifié malgré le refus : %q", cfg.GamesDir)
	}

	// "" : retour à la détection, choix effacé et persistant.
	rec = g.req("POST", "/v1/games/dir", []byte(`{"dir":""}`), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("retour détection : %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeGames(t, rec); out["set"] != false {
		t.Errorf("set après retour à la détection : %v", out)
	}
	if cfg := loadConfig(); cfg.GamesDir != "" {
		t.Errorf("games_dir non effacé : %q", cfg.GamesDir)
	}
}

func TestGamesInstallFlow(t *testing.T) {
	g := newGamesRig(t)
	dir := g.setDir("Games/non-steam")
	image := bytes.Repeat([]byte("wsquashfs-test-"), 700)
	n := int64(len(image))
	half := len(image) / 2
	name := "Jeu.wsquashfs"

	if rec := g.req("GET", "/v1/games/part?name="+name, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("part initial : %d", rec.Code)
	} else if p := decodeGames(t, rec); p["part_size"] != float64(0) || p["installed"] != false {
		t.Errorf("part initial : %v", p)
	}

	rec := g.putPart(name, 0, n, image[:half])
	if rec.Code != http.StatusOK || decodeGames(t, rec)["part_size"] != float64(half) {
		t.Fatalf("PUT 1 : %d %s", rec.Code, rec.Body.String())
	}
	rec = g.putPart(name, int64(half), n, image[half:])
	if rec.Code != http.StatusOK || decodeGames(t, rec)["part_size"] != float64(n) {
		t.Fatalf("PUT 2 : %d %s", rec.Code, rec.Body.String())
	}
	rec = g.commit(name, n, sumHex(image))
	if rec.Code != http.StatusOK {
		t.Fatalf("commit : %d %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("image installée absente ou différente (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dir, name+".part")); !os.IsNotExist(err) {
		t.Errorf(".part encore présent après commit : %v", err)
	}

	rec = g.req("GET", "/v1/games/list", nil, nil)
	list := decodeGames(t, rec)
	games, _ := list["games"].([]any)
	if len(games) != 1 || list["dir"] != dir || list["set"] != true || len(list["parts"].([]any)) != 0 {
		t.Fatalf("liste : %v", list)
	}
	if first := games[0].(map[string]any); first["name"] != name || first["size"] != float64(n) {
		t.Errorf("entrée de liste : %v", first)
	}
	if free, _ := list["free"].(float64); free <= 0 {
		t.Errorf("espace libre : %v", list["free"])
	}

	if rec := g.req("GET", "/v1/games/part?name="+name, nil, nil); decodeGames(t, rec)["installed"] != true {
		t.Errorf("part après installation : %s", rec.Body.String())
	}
	if rec := g.putPart(name, 0, n, image); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "déjà installé") {
		t.Errorf("réinstallation : %d %s", rec.Code, rec.Body.String())
	}
}

func TestGamesResumeAndRefusals(t *testing.T) {
	g := newGamesRig(t)
	dir := g.setDir("Games/non-steam")
	image := bytes.Repeat([]byte("reprise-"), 1000)
	n := int64(len(image))
	name := "Reprise.wsquashfs"
	part := filepath.Join(dir, name+".part")

	// Commit sans envoi : 404.
	if rec := g.commit(name, n, sumHex(image)); rec.Code != http.StatusNotFound {
		t.Errorf("commit sans envoi : %d", rec.Code)
	}
	// Coupure : le corps s'arrête avant la taille annoncée, ce qui est reçu reste.
	if rec := g.putPart(name, 0, n, image[:300]); rec.Code != http.StatusOK || decodeGames(t, rec)["part_size"] != float64(300) {
		t.Fatalf("PUT partiel : %d %s", rec.Code, rec.Body.String())
	}
	if rec := g.req("GET", "/v1/games/part?name="+name, nil, nil); decodeGames(t, rec)["part_size"] != float64(300) {
		t.Errorf("part après coupure : %s", rec.Body.String())
	}
	// Mauvais décalage : 409 avec la taille à reprendre.
	for _, off := range []int64{0, 100, 301} {
		rec := g.putPart(name, off, n, image[off:])
		out := decodeGames(t, rec)
		if rec.Code != http.StatusConflict || out["detail"] != "décalage" || out["part_size"] != float64(300) {
			t.Errorf("décalage %d : %d %s", off, rec.Code, rec.Body.String())
		}
	}
	// Reprise au bon décalage.
	if rec := g.putPart(name, 300, n, image[300:]); rec.Code != http.StatusOK || decodeGames(t, rec)["part_size"] != float64(n) {
		t.Fatalf("reprise : %d %s", rec.Code, rec.Body.String())
	}
	// Taille annoncée au commit fausse : 409, rien supprimé.
	if rec := g.commit(name, n-1, sumHex(image)); rec.Code != http.StatusConflict || decodeGames(t, rec)["detail"] != "taille" {
		t.Errorf("commit taille fausse : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(part); err != nil {
		t.Errorf(".part supprimé par un commit de taille fausse : %v", err)
	}
	// Empreinte fausse : 422, .part supprimé.
	if rec := g.commit(name, n, strings.Repeat("0", 64)); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("commit mauvais sha : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf(".part encore présent après empreinte fausse : %v", err)
	}
	if rec := g.req("GET", "/v1/games/part?name="+name, nil, nil); decodeGames(t, rec)["part_size"] != float64(0) {
		t.Errorf("part non vide après empreinte fausse : %s", rec.Body.String())
	}
	// Empreinte mal formée : 400.
	if rec := g.commit(name, n, "pas-une-empreinte"); rec.Code != http.StatusBadRequest {
		t.Errorf("empreinte mal formée : %d", rec.Code)
	}

	// Espace insuffisant : 507, sans rien écrire.
	if rec := g.putPart("Gros.wsquashfs", 0, 1<<60, []byte("x")); rec.Code != http.StatusInsufficientStorage || !strings.Contains(rec.Body.String(), "espace insuffisant") {
		t.Errorf("espace insuffisant : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "Gros.wsquashfs.part")); !os.IsNotExist(err) {
		t.Errorf("fichier créé malgré l'espace insuffisant : %v", err)
	}

	// Noms refusés : 400 partout.
	for _, bad := range []string{"../x.wsquashfs", "x.exe", "sous/dossier.wsquashfs", ".caché.wsquashfs", "Jeu.wsquashfs.wsquashfs", ""} {
		if rec := g.putPart(bad, 0, 4, []byte("hsqs")); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT nom %q : %d, attendu 400", bad, rec.Code)
		}
		if rec := g.commit(bad, 4, sumHex([]byte("hsqs"))); rec.Code != http.StatusBadRequest {
			t.Errorf("commit nom %q : %d, attendu 400", bad, rec.Code)
		}
	}
	// Décalage ou taille totale invalides : 400.
	if rec := g.putPart(name, n+1, n, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("décalage au-delà du total : %d", rec.Code)
	}
	if rec := g.req("PUT", "/v1/games/file?name="+name+"&offset=0", []byte("x"), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("sans taille totale : %d", rec.Code)
	}
	// Un seul envoi à la fois par nom.
	if !g.s.takeUpload("Occupe.wsquashfs") {
		t.Fatal("réservation de test impossible")
	}
	if rec := g.putPart("Occupe.wsquashfs", 0, 4, []byte("hsqs")); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "envoi en cours") {
		t.Errorf("envoi concurrent : %d %s", rec.Code, rec.Body.String())
	}
	g.s.releaseUpload("Occupe.wsquashfs")
}

func TestGamesDelete(t *testing.T) {
	g := newGamesRig(t)
	dir := g.setDir("Games/non-steam")
	name := "Suppr.wsquashfs"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".part"), []byte("hs"), 0o644); err != nil {
		t.Fatal(err)
	}
	del := "/v1/games/file?name=" + name

	// Jeu verrouillé (lancé ou en maintenance) : 409, rien supprimé.
	testLockedGame = "Suppr"
	if rec := g.req("DELETE", del, nil, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "jeu monté ou en cours") {
		t.Errorf("jeu verrouillé : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Errorf("image supprimée malgré le verrou : %v", err)
	}
	testLockedGame = ""

	rec := g.req("DELETE", del, nil, nil)
	if rec.Code != http.StatusOK || decodeGames(t, rec)["removed"] != true {
		t.Fatalf("suppression : %d %s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{name, name + ".part"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("%s encore présent : %v", p, err)
		}
	}
	if rec := g.req("DELETE", "/v1/games/file?name=Rien.wsquashfs", nil, nil); rec.Code != http.StatusOK || decodeGames(t, rec)["removed"] != false {
		t.Errorf("suppression sans fichier : %d %s", rec.Code, rec.Body.String())
	}
	if rec := g.req("DELETE", "/v1/games/file?name=../x.wsquashfs", nil, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("nom invalide : %d", rec.Code)
	}
}

// TestGamesFirstSendCreatesDir : sans choix manuel ni image, l'installation va dans roms/win ; ce
// dossier supprimé, dans roms/ : aucun dossier n'est créé.
func TestGamesFirstSend(t *testing.T) {
	g := newGamesRig(t)
	// L'image de roms/ de la fixture fait de roms/win le dossier détecté : on la retire.
	if err := os.Remove(filepath.Join(g.home, "roms", "win", "Jeu.wsquashfs")); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(g.home, "roms", "win")
	rec := g.req("GET", "/v1/games/list", nil, nil)
	list := decodeGames(t, rec)
	if list["dir"] != want || list["set"] != false || len(list["games"].([]any)) != 0 {
		t.Fatalf("liste sans dossier : %v", list)
	}
	if err := os.RemoveAll(want); err != nil {
		t.Fatal(err)
	}
	image := []byte("hsqs-premier")
	if rec := g.putPart("Premier.wsquashfs", 0, int64(len(image)), image); rec.Code != http.StatusOK {
		t.Fatalf("premier envoi : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(g.home, "roms", "Premier.wsquashfs.part")); err != nil {
		t.Errorf(".part absent : %v", err)
	}
	if isDirPath(want) {
		t.Error("roms/win recréé")
	}
	if rec := g.commit("Premier.wsquashfs", int64(len(image)), sumHex(image)); rec.Code != http.StatusOK {
		t.Errorf("commit : %d %s", rec.Code, rec.Body.String())
	}
}

func TestGamesInfoVersion(t *testing.T) {
	g := newGamesRig(t)
	rec := g.req("GET", "/v1/info", nil, nil)
	info := decodeGames(t, rec)
	dir, _ := info["games_dir"].(string)
	if info["version"] != agentVersion || !filepath.IsAbs(dir) || info["games_dir_set"] != false {
		t.Errorf("/v1/info : %v", info)
	}
}

// TestGamesListFolders : les dossiers de jeu `*.pc` du dossier des jeux sont listés (nom et date) ;
// un dossier caché, un fichier `.pc` ou un autre dossier ne le sont pas.
func TestGamesListFolders(t *testing.T) {
	g := newGamesRig(t)
	win := filepath.Join(g.home, "roms", "win")
	for _, d := range []string{"Jeu Dossier.pc", "Autre.PC", ".cache.pc", "Travail.wine"} {
		if err := os.MkdirAll(filepath.Join(win, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(win, "Faux.pc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	list := decodeGames(t, g.req("GET", "/v1/games/list", nil, nil))
	var names []string
	for _, f := range list["folders"].([]any) {
		entry := f.(map[string]any)
		if _, ok := entry["mtime"].(float64); !ok {
			t.Errorf("mtime absent : %v", entry)
		}
		names = append(names, entry["name"].(string))
	}
	if strings.Join(names, "|") != "Autre.PC|Jeu Dossier.pc" {
		t.Errorf("dossiers = %v", names)
	}
}

// TestGamesRomsSeulement : les installations vont dans le dossier roms déclaré, même hors de HOME
// (ludothèque montée ailleurs), et nulle part ailleurs ; dossier roms absent (partage non monté) :
// refus, rien n'est créé à sa place.
func TestGamesRomsSeulement(t *testing.T) {
	g := newGamesRig(t)
	base := realTempDir(t)
	roms, other := filepath.Join(base, "roms"), filepath.Join(base, "autre")
	win := filepath.Join(roms, "win")
	mkImages(t, win, 3)
	mkImages(t, other, 1)
	if err := os.Symlink(other, filepath.Join(roms, "sortie")); err != nil {
		t.Fatal(err)
	}
	g.config([]string{roms}, "")

	rec := g.req("GET", "/v1/games/list", nil, nil)
	if rec.Code != http.StatusOK || decodeGames(t, rec)["dir"] != win {
		t.Fatalf("liste : %d %s", rec.Code, rec.Body.String())
	}
	image := []byte("hsqs-hors-home")
	if rec := g.putPart("Neuf.wsquashfs", 0, int64(len(image)), image); rec.Code != http.StatusOK {
		t.Fatalf("envoi : %d %s", rec.Code, rec.Body.String())
	}
	if rec := g.commit("Neuf.wsquashfs", int64(len(image)), sumHex(image)); rec.Code != http.StatusOK {
		t.Fatalf("commit : %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := regularSize(filepath.Join(win, "Neuf.wsquashfs")); !ok {
		t.Fatal("image non installée dans le dossier roms")
	}

	post := func(dir string) int {
		body, _ := json.Marshal(map[string]string{"dir": dir})
		return g.req("POST", "/v1/games/dir", body, nil).Code
	}
	for _, dir := range []string{other, base, filepath.Join(roms, "sortie"), filepath.Join(roms, "..", "autre")} {
		if code := post(dir); code != http.StatusBadRequest {
			t.Errorf("POST %s : %d, attendu 400", dir, code)
		}
	}
	if code := post(win); code != http.StatusOK {
		t.Errorf("POST %s : %d, attendu 200", win, code)
	}
	// Racine déclarée : n'ouvre pas tout le système.
	g.config([]string{"/"}, "")
	if code := post(other); code != http.StatusBadRequest {
		t.Errorf("roms = / : POST %s : %d, attendu 400", other, code)
	}
	// Partage démonté après la détection : refus, et rien d'écrit au point de montage.
	absent := filepath.Join(base, "non-monte")
	g.config([]string{absent}, filepath.Join(absent, "win"))
	if rec := g.putPart("Autre.wsquashfs", 0, 4, []byte("hsqs")); rec.Code != http.StatusBadRequest {
		t.Errorf("roms absent : %d %s", rec.Code, rec.Body.String())
	}
	if isDirPath(absent) {
		t.Error("dossier créé à la place du partage")
	}
}

// TestGamesDetectionEnArrierePlan : une recherche lente (ludothèque sur un NAS) ne retient ni
// /v1/info ni les autres requêtes, et une seule tourne à la fois.
func TestGamesDetectionEnArrierePlan(t *testing.T) {
	g := newGamesRig(t)
	oldDetect, oldWait := gamesDetect, gamesInfoWait
	t.Cleanup(func() { gamesDetect, gamesInfoWait = oldDetect, oldWait })
	gamesInfoWait = 10 * time.Millisecond
	var calls atomic.Int32
	release := make(chan string)
	gamesDetect = func([]string) string { calls.Add(1); return <-release }
	win := filepath.Join(g.home, "roms", "win")

	infoDir := func() any {
		t.Helper()
		start := time.Now()
		rec := g.req("GET", "/v1/info", nil, nil)
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("/v1/info retenu %s par la recherche", d)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("/v1/info : %d", rec.Code)
		}
		return decodeGames(t, rec)["games_dir"]
	}
	if got := infoDir(); got != "" {
		t.Fatalf("dossier annoncé avant la fin de la recherche : %v", got)
	}
	// La liste a besoin du dossier : elle attend la même recherche.
	list := make(chan any, 1)
	go func() { list <- decodeGames(t, g.req("GET", "/v1/games/list", nil, nil))["dir"] }()
	infoDir()
	release <- win
	if got := <-list; got != win {
		t.Fatalf("liste : %v, attendu %s", got, win)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d recherches, attendu 1", n)
	}
}

// TestGamesRechercheSurEvenement : le dossier trouvé sert sans limite de durée ; la recherche ne
// repart que si les dossiers déclarés changent, si le dossier a disparu, ou si la liste est relue
// sur demande alors qu'il est vide.
func TestGamesRechercheSurEvenement(t *testing.T) {
	g := newGamesRig(t)
	oldDetect := gamesDetect
	t.Cleanup(func() { gamesDetect = oldDetect })
	var calls atomic.Int32
	gamesDetect = func(roms []string) string { calls.Add(1); return oldDetect(roms) }
	base := realTempDir(t)
	roms := filepath.Join(base, "roms")
	a, b := filepath.Join(roms, "a"), filepath.Join(roms, "b")
	mkImages(t, a, 2)
	mkImages(t, b, 1)
	g.config([]string{roms}, "")

	check := func(step, route, want string, searches int32) {
		t.Helper()
		key := "dir"
		if route == "/v1/info" {
			key = "games_dir"
		}
		calls.Store(0)
		rec := g.req("GET", route, nil, nil)
		if got := decodeGames(t, rec)[key]; got != want {
			t.Errorf("%s : dossier %v, attendu %s", step, got, want)
		}
		if n := calls.Load(); n != searches {
			t.Errorf("%s : %d recherches, attendu %d", step, n, searches)
		}
	}
	check("démarrage", "/v1/games/list", a, 1)
	g.s.gamesMu.Lock()
	g.s.gamesDetectedAt = time.Now().Add(-1000 * time.Hour)
	g.s.gamesMu.Unlock()
	check("résultat ancien", "/v1/games/list?refresh=1", a, 0)
	check("résultat ancien", "/v1/info", a, 0)

	// Désinstallations : le dossier ne change pas en cours de route, même si un autre a plus d'images.
	if rec := g.req("DELETE", "/v1/games/file?name=jeu.wsquashfs", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("suppression : %d", rec.Code)
	}
	mkImages(t, b, 3)
	check("après une désinstallation", "/v1/games/list", a, 0)

	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}
	check("dossier disparu", "/v1/info", b, 1)

	vide := filepath.Join(base, "vide")
	mkImages(t, filepath.Join(vide, "win"), 0)
	g.config([]string{vide}, "")
	check("autre dossier déclaré", "/v1/games/list", filepath.Join(vide, "win"), 1)
	check("dossier vide, état de la machine", "/v1/info", filepath.Join(vide, "win"), 0)
	// Envoi en cours dans le dossier vide : il n'est pas abandonné pour un autre.
	part := filepath.Join(vide, "win", "Neuf.wsquashfs.part")
	if err := os.WriteFile(part, []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	mkImages(t, filepath.Join(vide, "pc"), 1)
	check("envoi en cours", "/v1/games/list?refresh=1", filepath.Join(vide, "win"), 0)
	if err := os.Remove(part); err != nil {
		t.Fatal(err)
	}
	check("relecture périodique", "/v1/games/list", filepath.Join(vide, "win"), 0)
	check("images arrivées ailleurs", "/v1/games/list?refresh=1", filepath.Join(vide, "pc"), 1)
}

// renameRig : rig des jeux avec une synchro dont le dossier des sauvegardes est saves (sous HOME).
func renameRig(t *testing.T) (g *gamesRig, dir, saves string) {
	t.Helper()
	g = newGamesRig(t)
	dir = g.setDir("Games/non-steam")
	saves = filepath.Join(g.home, "saves")
	sy := savesync.New(savesync.Env{SavesDir: saves})
	g.s.env.Syncer = func() *savesync.Syncer { return sy }
	return g, dir, saves
}

// renameReq : POST /v1/games/rename.
func renameReq(g *gamesRig, from, to string, folder bool) *httptest.ResponseRecorder {
	return g.req("POST", "/v1/games/rename", jsonBody(map[string]any{"from": from, "to": to, "folder": folder}), nil)
}

// TestGamesRenameImage : l'image installée et son contexte suivent le nouveau nom.
func TestGamesRenameImage(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(saves, "jeua", "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("renommage : %d %s", rec.Code, rec.Body.String())
	}
	v := decodeGames(t, rec)
	if v["renamed"] != true || v["moved"] != true || v["from_key"] != "jeua" || v["to_key"] != "jeub" {
		t.Errorf("réponse : %v", v)
	}
	if _, err := os.Stat(filepath.Join(dir, "jeua.wsquashfs")); !os.IsNotExist(err) {
		t.Errorf("ancienne image encore présente : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "jeub.wsquashfs")); err != nil {
		t.Errorf("nouvelle image absente : %v", err)
	}
	if _, err := os.Stat(filepath.Join(saves, "jeub", "pfx")); err != nil {
		t.Errorf("contexte non déplacé : %v", err)
	}
	if _, err := os.Stat(filepath.Join(saves, "jeua")); !os.IsNotExist(err) {
		t.Errorf("ancien contexte encore présent : %v", err)
	}
	if rec := g.req("GET", "/v1/info", nil, nil); decodeGames(t, rec)["version"] != agentVersion {
		t.Errorf("version de l'agent : %v", decodeGames(t, rec)["version"])
	}
}

// TestGamesRenameFolder : un dossier de jeu `.pc` est renommé.
func TestGamesRenameFolder(t *testing.T) {
	g, dir, _ := renameRig(t)
	if err := os.Mkdir(filepath.Join(dir, "jeua.pc"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", true)
	if rec.Code != http.StatusOK || decodeGames(t, rec)["renamed"] != true {
		t.Fatalf("renommage du dossier : %d %s", rec.Code, rec.Body.String())
	}
	if fi, err := os.Stat(filepath.Join(dir, "jeub.pc")); err != nil || !fi.IsDir() {
		t.Errorf("dossier cible absent : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "jeua.pc")); !os.IsNotExist(err) {
		t.Errorf("ancien dossier encore présent : %v", err)
	}
}

// TestGamesRenameNotInstalled : sans copie installée, le contexte est renommé et renamed est faux.
func TestGamesRenameNotInstalled(t *testing.T) {
	g, _, saves := renameRig(t)
	if err := os.MkdirAll(filepath.Join(saves, "jeua", "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusOK || decodeGames(t, rec)["renamed"] != false {
		t.Fatalf("sans copie : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(saves, "jeub", "pfx")); err != nil {
		t.Errorf("contexte non déplacé : %v", err)
	}
}

// TestGamesRenameNotInstalledOtherNameKeepsContext : la copie installée sous un autre nom (même clé)
// possède le contexte : renommer un nom non installé ne le déplace pas, réponse 200 sans renommage.
func TestGamesRenameNotInstalledOtherNameKeepsContext(t *testing.T) {
	g, _, saves := renameRig(t)
	sy := savesync.New(savesync.Env{SavesDir: saves})
	key := sy.NameKey("Jeu (v1.0)")
	if err := sy.SaveIdentity(key, savesync.Identity{Name: "Jeu (v1.1)"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(saves, key, "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "Jeu (v1.0)", "Jeu (v2)", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("renommage sans copie : %d %s", rec.Code, rec.Body.String())
	}
	v := decodeGames(t, rec)
	if v["renamed"] != false || v["moved"] != false || v["from_key"] != key || v["to_key"] != key {
		t.Errorf("réponse : %v", v)
	}
	if _, err := os.Stat(filepath.Join(saves, key, "pfx")); err != nil {
		t.Errorf("contexte de l'autre copie déplacé : %v", err)
	}
	if id, ok := sy.LoadIdentity(key); !ok || id.Name != "Jeu (v1.1)" {
		t.Errorf("identité de l'autre copie modifiée : %+v %v", id, ok)
	}
}

// TestGamesRenameTargetExists : une image déjà installée sous le nouveau nom : 409, rien ne bouge.
func TestGamesRenameTargetExists(t *testing.T) {
	g, dir, _ := renameRig(t)
	for _, n := range []string{"jeua.wsquashfs", "jeub.wsquashfs"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("hsqs"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cible déjà présente") {
		t.Errorf("cible présente : %d %s", rec.Code, rec.Body.String())
	}
	for _, n := range []string{"jeua.wsquashfs", "jeub.wsquashfs"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s touché : %v", n, err)
		}
	}
}

// TestGamesRenameContextCollision : le nouveau nom a déjà son contexte : 409, copie et contexte intacts.
func TestGamesRenameContextCollision(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"jeua", "jeub"} {
		if err := os.MkdirAll(filepath.Join(saves, k, "pfx"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "contexte déjà présent sous la nouvelle clé") {
		t.Fatalf("collision de contexte : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "jeua.wsquashfs")); err != nil {
		t.Errorf("copie touchée : %v", err)
	}
	if _, err := os.Stat(filepath.Join(saves, "jeua", "pfx")); err != nil {
		t.Errorf("contexte ancien touché : %v", err)
	}
}

// TestGamesRenameBusy : jeu lancé ou en maintenance, ancien ou nouveau nom : 409, rien ne bouge.
func TestGamesRenameBusy(t *testing.T) {
	g, dir, _ := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, busy := range []string{"jeua", "jeub"} {
		testLockedGame = busy
		rec := renameReq(g, "jeua", "jeub", false)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "jeu monté ou en cours") {
			t.Errorf("verrou sur %s : %d %s", busy, rec.Code, rec.Body.String())
		}
	}
	testLockedGame = ""
	if _, err := os.Stat(filepath.Join(dir, "jeua.wsquashfs")); err != nil {
		t.Errorf("copie touchée : %v", err)
	}
}

// TestGamesRenameInvalid : noms refusés (400) : chemin, préfixe réservé, nom identique.
func TestGamesRenameInvalid(t *testing.T) {
	g, _, _ := renameRig(t)
	for _, c := range [][2]string{{"../x", "jeub"}, {"jeua", "a/b"}, {"dossier:jeua", "jeub"}, {"switch:0100", "jeub"}, {"jeua", "jeua"}, {"", "jeub"}} {
		if rec := renameReq(g, c[0], c[1], false); rec.Code != http.StatusBadRequest {
			t.Errorf("%q -> %q : %d %s", c[0], c[1], rec.Code, rec.Body.String())
		}
	}
	if rec := g.req("POST", "/v1/games/rename", []byte("pas du json"), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("corps illisible : %d", rec.Code)
	}
}

// flockLocks : LockIdleGame avec de vrais verrous flock, un par clé (comme le lanceur) : un second
// verrou sur la même clé échoue, même dans le même processus.
func flockLocks(t *testing.T, g *gamesRig, sy *savesync.Syncer) {
	t.Helper()
	locks := t.TempDir()
	g.s.env.LockIdleGame = func(name string) (*os.File, bool) {
		if name == testLockedGame {
			return nil, false
		}
		f, err := os.OpenFile(filepath.Join(locks, sy.NameKey(name)), os.O_CREATE|os.O_RDONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			f.Close()
			return nil, false
		}
		return f, true
	}
}

// TestGamesRenameSameKey : un changement de nom qui garde la clé (F1 22 -> F1® 22 (2022)) n'échoue pas
// sur son propre verrou.
func TestGamesRenameSameKey(t *testing.T) {
	g, dir, saves := renameRig(t)
	sy := savesync.New(savesync.Env{SavesDir: saves})
	flockLocks(t, g, sy)
	from, to := "F1 22", "F1® 22 (2022)"
	if sy.NameKey(from) != sy.NameKey(to) {
		t.Fatalf("clés différentes (%q, %q) : le cas ne teste pas le verrou", sy.NameKey(from), sy.NameKey(to))
	}
	if err := os.WriteFile(filepath.Join(dir, from+".wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, from, to, false)
	if rec.Code != http.StatusOK || decodeGames(t, rec)["renamed"] != true {
		t.Fatalf("même clé : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, to+".wsquashfs")); err != nil {
		t.Errorf("image renommée absente : %v", err)
	}
}

// TestGamesRenameStatError : une erreur autre que « absent » sur la copie : 500, rien ne bouge.
func TestGamesRenameStatError(t *testing.T) {
	g, _, saves := renameRig(t)
	long := strings.Repeat("é", 200) // 200 caractères valides, nom de fichier de plus de 255 octets
	if err := os.MkdirAll(filepath.Join(saves, savesync.New(savesync.Env{SavesDir: saves}).NameKey(long), "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, long, "jeub", false)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("erreur de lecture : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(saves, savesync.New(savesync.Env{SavesDir: saves}).NameKey(long), "pfx")); err != nil {
		t.Errorf("contexte déplacé malgré l'erreur : %v", err)
	}
}

// TestGamesRenameWrongType : une image qui est un dossier (ou un dossier `.pc` qui est un fichier) : 400.
func TestGamesRenameWrongType(t *testing.T) {
	g, dir, _ := renameRig(t)
	if err := os.Mkdir(filepath.Join(dir, "jeua.wsquashfs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := renameReq(g, "jeua", "jeub", false); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "type inattendu") {
		t.Errorf("image qui est un dossier : %d %s", rec.Code, rec.Body.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "jeuc.pc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := renameReq(g, "jeuc", "jeud", true); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "type inattendu") {
		t.Errorf("dossier qui est un fichier : %d %s", rec.Code, rec.Body.String())
	}
}

// TestGamesRenameAlreadyRenamedSharedStorage : le manager a déjà renommé l'image (stockage partagé) : seule
// la cible existe, le contexte est encore sous la clé de l'ancien nom. Réponse 200, already vrai, le
// contexte suit le nouveau nom, le fichier n'est pas touché.
func TestGamesRenameAlreadyRenamedSharedStorage(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeub.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	sy := savesync.New(savesync.Env{SavesDir: saves})
	if err := sy.SaveIdentity(sy.NameKey("jeua"), savesync.Identity{Name: "jeua"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(saves, sy.NameKey("jeua"), "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("déjà renommé : %d %s", rec.Code, rec.Body.String())
	}
	v := decodeGames(t, rec)
	if v["renamed"] != false || v["moved"] != true || v["already"] != true {
		t.Errorf("réponse : %v", v)
	}
	if _, err := os.Stat(filepath.Join(saves, "jeub", "pfx")); err != nil {
		t.Errorf("contexte non déplacé sous la nouvelle clé : %v", err)
	}
	if _, err := os.Stat(filepath.Join(saves, sy.NameKey("jeua"))); !os.IsNotExist(err) {
		t.Errorf("ancien contexte encore présent : %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "jeub.wsquashfs")); err != nil {
		t.Errorf("image touchée : %v", err)
	}
}

// TestGamesRenameAlreadyRenamedFolder : variante dossier `.pc` déjà renommé par le manager.
func TestGamesRenameAlreadyRenamedFolder(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.Mkdir(filepath.Join(dir, "jeub.pc"), 0o755); err != nil {
		t.Fatal(err)
	}
	sy := savesync.New(savesync.Env{SavesDir: saves})
	if err := sy.SaveIdentity(sy.NameKey("jeua"), savesync.Identity{Name: "jeua"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(saves, sy.NameKey("jeua"), "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("dossier déjà renommé : %d %s", rec.Code, rec.Body.String())
	}
	v := decodeGames(t, rec)
	if v["renamed"] != false || v["moved"] != true || v["already"] != true {
		t.Errorf("réponse : %v", v)
	}
	if _, err := os.Stat(filepath.Join(saves, "jeub", "pfx")); err != nil {
		t.Errorf("contexte non déplacé sous la nouvelle clé : %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "jeub.pc")); err != nil || !fi.IsDir() {
		t.Errorf("dossier touché : %v", err)
	}
}

// TestGamesRenameAlreadyRenamedWrongType : seule une cible de mauvais type (dossier à la place d'une
// image) alors que la source est absente : 409, rien ne bouge.
func TestGamesRenameAlreadyRenamedWrongType(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.Mkdir(filepath.Join(dir, "jeub.wsquashfs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(saves, "jeua", "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := renameReq(g, "jeua", "jeub", false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cible déjà présente") {
		t.Errorf("cible de mauvais type : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(saves, "jeua", "pfx")); err != nil {
		t.Errorf("contexte touché : %v", err)
	}
}

// TestGamesRenamePartTarget : un envoi du nouveau nom en cours : 409 ; un envoi de l'ancien nom reste sur place.
func TestGamesRenamePartTarget(t *testing.T) {
	g, dir, _ := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jeub.wsquashfs.part"), []byte("hs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := renameReq(g, "jeua", "jeub", false); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "cible déjà présente") {
		t.Fatalf("envoi du nouveau nom : %d %s", rec.Code, rec.Body.String())
	}
	if err := os.Remove(filepath.Join(dir, "jeub.wsquashfs.part")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs.part"), []byte("hs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := renameReq(g, "jeua", "jeub", false); rec.Code != http.StatusOK {
		t.Fatalf("envoi de l'ancien nom : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "jeua.wsquashfs.part")); err != nil {
		t.Errorf("envoi de l'ancien nom déplacé : %v", err)
	}
}

// TestGamesRenameSteamKeepsImageRecord : jeu avec numéro Steam : la clé reste, le chemin d'image
// mémorisé suit le fichier renommé.
func TestGamesRenameSteamKeepsImageRecord(t *testing.T) {
	g, dir, saves := renameRig(t)
	if err := os.WriteFile(filepath.Join(dir, "jeua.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.s.env.Syncer().SaveIdentity("jeua", savesync.Identity{Name: "jeua", AppID: "1234"}); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(saves, ".images", "jeua")
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(filepath.Join(dir, "jeua.wsquashfs")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := renameReq(g, "jeua", "jeub", false); rec.Code != http.StatusOK {
		t.Fatalf("renommage : %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(record); string(got) != filepath.Join(dir, "jeub.wsquashfs")+"\n" {
		t.Errorf("chemin mémorisé : %q", got)
	}
}
