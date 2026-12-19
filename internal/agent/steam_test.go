package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"wsquashfs-launcher/internal/steam"
)

const (
	steamPNG  = "\x89PNG\r\n\x1a\nimage"
	steamJPEG = "\xff\xd8\xff\xe0image"
)

// steamRig : agent de test avec un Steam (un compte) et un faux /proc ; dossier d'installation roms/win.
type steamRig struct {
	*gamesRig
	dir  string     // dossier d'installation
	user steam.User // compte

	terminated []int // PID que l'agent aurait arrêtés par SIGTERM
}

func newSteamRig(t *testing.T) *steamRig {
	t.Helper()
	g := newGamesRig(t)
	proc := filepath.Join(g.home, "proc")
	user := filepath.Join(g.home, ".local/share/Steam/userdata/42")
	for _, d := range []string{proc, filepath.Join(user, "config")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(user, "config/cloudstorage"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"cloudstorage/cloud-storage-namespace-1.json":          "[]",
		"cloudstorage/cloud-storage-namespace-1.modified.json": "[]",
		"localconfig.vdf": "\"UserLocalConfigStore\"\n{\n\t\"WebStorage\"\n\t{\n\t}\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(user, "config", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldProc, oldTerminate := steamProc, steamTerminate
	t.Cleanup(func() { steamProc, steamTerminate = oldProc, oldTerminate })
	rig := &steamRig{gamesRig: g, dir: g.setDir("win"), user: steam.User{Dir: user}}
	steamProc = proc
	steamTerminate = func(pid int) { rig.terminated = append(rig.terminated, pid) } // jamais un vrai signal
	return rig
}

// process : un faux processus ; retiré par le rappel rendu.
func (g *steamRig) process(pid int, comm string, args ...string) func() {
	g.t.Helper()
	dir := filepath.Join(steamProc, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		g.t.Fatal(err)
	}
	for name, text := range map[string]string{"comm": comm, "cmdline": strings.Join(args, "\x00"), "stat": "1 (x) S 1", "environ": "PATH=" + os.Getenv("PATH")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			g.t.Fatal(err)
		}
	}
	return func() { _ = os.RemoveAll(dir) }
}

func (g *steamRig) call(code int, method, target, body string) map[string]any {
	g.t.Helper()
	rec := g.req(method, target, []byte(body), nil)
	if rec.Code != code {
		g.t.Fatalf("%s %s : code %d, attendu %d : %s", method, target, rec.Code, code, rec.Body.String())
	}
	return decodeGames(g.t, rec)
}

func (g *steamRig) add(name, title string) map[string]any {
	g.t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "title": title})
	return g.call(200, "POST", "/v1/steam/shortcut", string(body))
}

// titles : « titre → fichier » de chaque raccourci du compte.
func (g *steamRig) titles() []string {
	g.t.Helper()
	f, err := g.user.Load()
	if err != nil {
		g.t.Fatal(err)
	}
	out := []string{}
	for _, e := range f.Entries() {
		out = append(out, e.Title()+" → "+filepath.Base(e.Image(filepath.Base(testExe))))
	}
	return out
}

// shelf : numéros des jeux rangés dans la collection du lanceur ; faux si elle n'existe pas.
func (g *steamRig) shelf() ([]uint32, bool) {
	g.t.Helper()
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(g.user.Dir, "config", name))
		if err != nil {
			g.t.Fatal(err)
		}
		return string(data)
	}
	var all map[string]struct{ Added []uint32 }
	if _, rest, ok := strings.Cut(read("localconfig.vdf"), "\"user-collections\"\t\t\""); ok {
		value, _, _ := strings.Cut(rest, "\"\n")
		if err := json.Unmarshal([]byte(strings.ReplaceAll(value, `\"`, `"`)), &all); err != nil {
			g.t.Fatal(err)
		}
	}
	return all["wsquashfs"].Added, strings.Contains(read("cloudstorage/cloud-storage-namespace-1.json"), `\"name\":\"WSquash\"`)
}

func (g *steamRig) shortcuts() []steamShortcut {
	g.t.Helper()
	var v struct {
		Shortcuts []steamShortcut `json:"shortcuts"`
	}
	rec := g.req("GET", "/v1/steam", nil, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 200 {
		g.t.Fatalf("GET /v1/steam : %d %s", rec.Code, rec.Body.String())
	}
	return v.Shortcuts
}

func TestSteamAddWithArt(t *testing.T) {
	g := newSteamRig(t)
	if got := g.shortcuts(); len(got) != 0 {
		t.Fatalf("aucun raccourci attendu : %v", got)
	}
	v := g.add("Jeu.wsquashfs", " Mon Jeu ")
	if v["state"] != "done" || uint32(v["appid"].(float64)) != steam.AppID(testExe, "Mon Jeu") {
		t.Fatalf("ajout : %v", v)
	}
	for _, kind := range steam.Kinds {
		if v := g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind="+kind, steamPNG); v["state"] != "done" {
			t.Errorf("%s : %v", kind, v)
		}
	}
	got := g.shortcuts()
	if len(got) != 1 || got[0].Title != "Mon Jeu" || got[0].Pending != "" || !slices.Equal(got[0].Art, steam.Kinds) {
		t.Fatalf("raccourci : %+v", got)
	}
	f, _ := g.user.Load()
	if icon := f.Entries()[0].Icon(); filepath.Base(icon) != strconv.FormatUint(uint64(got[0].AppID), 10)+"_icon.png" {
		t.Errorf("icône du raccourci : %q", icon)
	}
	// Autre titre : le même raccourci, le même numéro.
	if v := g.add("Jeu.wsquashfs", "Autre titre"); uint32(v["appid"].(float64)) != got[0].AppID {
		t.Errorf("numéro changé : %v", v)
	}
	if titles := g.titles(); !slices.Equal(titles, []string{"Autre titre → Jeu.wsquashfs"}) {
		t.Errorf("raccourcis : %v", titles)
	}
	if v := g.call(200, "DELETE", "/v1/steam/shortcut?name=Jeu.wsquashfs", ""); v["removed"] != true || v["state"] != "done" {
		t.Errorf("retrait : %v", v)
	}
	if files, _ := os.ReadDir(filepath.Join(g.user.Dir, "config/grid")); len(files) != 0 || len(g.titles()) != 0 {
		t.Errorf("restes : %v %v", files, g.titles())
	}
	if v := g.call(200, "DELETE", "/v1/steam/shortcut?name=Jeu.wsquashfs", ""); v["removed"] != false {
		t.Errorf("second retrait : %v", v)
	}
}

func TestSteamFolderGameAndSameTitle(t *testing.T) {
	g := newSteamRig(t)
	if err := os.Mkdir(filepath.Join(g.dir, "Jeu.pc"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, b := g.add("Jeu.wsquashfs", "Jeu"), g.add("Jeu.pc", "Jeu")
	if a["appid"] == b["appid"] {
		t.Error("deux jeux de même titre : même numéro, donc mêmes images")
	}
	if got := g.shortcuts(); len(got) != 2 || got[0].Name != "Jeu.pc" {
		t.Errorf("raccourcis : %+v", got)
	}
}

func TestSteamOpenWaitsForClose(t *testing.T) {
	g := newSteamRig(t)
	oldPoll := steamPollWait
	t.Cleanup(func() { steamPollWait = oldPoll })
	steamPollWait = 5 * time.Millisecond
	stop := g.process(50, "steam", "steam")
	g.s.steamResume()
	if v := g.add("Jeu.wsquashfs", "Jeu"); v["state"] != "pending" {
		t.Fatalf("Steam ouvert : %v", v)
	}
	if v := g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=icon", steamPNG); v["state"] != "pending" {
		t.Fatalf("image, Steam ouvert : %v", v)
	}
	time.Sleep(50 * time.Millisecond)
	if titles := g.titles(); len(titles) != 0 {
		t.Fatalf("écrit pendant que Steam est ouvert : %v", titles)
	}
	if got := g.shortcuts(); len(got) != 1 || got[0].Pending != "add" || !slices.Equal(got[0].Art, []string{"icon"}) {
		t.Fatalf("en attente : %+v", got)
	}
	stop()
	for end := time.Now().Add(5 * time.Second); len(g.titles()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("demande non faite à la fermeture de Steam")
		}
	}
	f, _ := g.user.Load()
	if f.Entries()[0].Icon() == "" {
		t.Error("icône absente du raccourci")
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) { // guet terminé
		g.s.steamMu.Lock()
		watching := g.s.steamWatching
		g.s.steamMu.Unlock()
		if !watching {
			break
		}
		if time.Now().After(end) {
			t.Fatal("l'agent guette encore sans demande en attente")
		}
	}
	if _, err := os.Stat(steamPendingPath()); !os.IsNotExist(err) {
		t.Error("demande encore enregistrée")
	}
}

func TestSteamPendingCancelledAndResumed(t *testing.T) {
	g := newSteamRig(t)
	stop := g.process(50, "steam", "steam")
	g.add("Jeu.wsquashfs", "Jeu")
	g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=cover", steamJPEG)
	if v := g.call(200, "DELETE", "/v1/steam/shortcut?name=Jeu.wsquashfs", ""); v["removed"] != true || v["state"] != "done" {
		t.Errorf("ajout annulé : %v", v)
	}
	if files, _ := os.ReadDir(filepath.Join(g.user.Dir, "config/grid")); len(files) != 0 || len(g.shortcuts()) != 0 {
		t.Errorf("restes d'un ajout annulé : %v", files)
	}
	// Demande restée en attente, agent relancé Steam fermé : faite au démarrage.
	g.add("Jeu.wsquashfs", "Jeu")
	stop()
	g.s.steamResume()
	if titles := g.titles(); !slices.Equal(titles, []string{"Jeu → Jeu.wsquashfs"}) {
		t.Errorf("reprise : %v", titles)
	}
	// Retrait demandé Steam ouvert, puis ajouté de nouveau : le raccourci reste, avec ses images.
	g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=cover", steamJPEG)
	stop = g.process(50, "steam", "steam")
	if v := g.call(200, "DELETE", "/v1/steam/shortcut?name=Jeu.wsquashfs", ""); v["state"] != "pending" {
		t.Errorf("retrait : %v", v)
	}
	if got := g.shortcuts(); len(got) != 1 || got[0].Pending != "remove" {
		t.Errorf("retrait en attente : %+v", got)
	}
	g.add("Jeu.wsquashfs", "Jeu")
	stop()
	g.s.steamResume()
	if got := g.shortcuts(); len(got) != 1 || got[0].Pending != "" || !slices.Equal(got[0].Art, []string{"cover"}) {
		t.Errorf("après annulation du retrait : %+v", got)
	}
}

// Raccourci posé par Steam ROM Manager (chemin par un lien, ancienne icône) à côté d'un autre jeu.
func TestSteamKnownShortcutIsReused(t *testing.T) {
	g := newSteamRig(t)
	link := filepath.Join(g.home, "lien")
	if err := os.Symlink(g.dir, link); err != nil {
		t.Fatal(err)
	}
	f, _ := steam.Parse(nil)
	f.Add(steam.Shortcut{ID: 0x80000007, Title: "Étranger", Exe: "/usr/bin/autre", Image: "/x/Jeu.wsquashfs"})
	f.Add(steam.Shortcut{ID: 0x80000008, Title: "Nom de SRM", Exe: testExe, Image: filepath.Join(link, "Jeu.wsquashfs"), Icon: "/x/80_icon.ico"})
	if err := g.user.Save(f); err != nil {
		t.Fatal(err)
	}
	got := g.shortcuts()
	if len(got) != 1 || got[0].Name != "Jeu.wsquashfs" || got[0].AppID != 0x80000008 || got[0].Title != "Nom de SRM" {
		t.Fatalf("jeu déjà dans Steam : %+v", got)
	}
	// Images seules : ni le nom ni le numéro ne changent.
	g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=icon", steamPNG)
	if got = g.shortcuts(); got[0].Title != "Nom de SRM" || got[0].AppID != 0x80000008 || !slices.Equal(got[0].Art, []string{"icon"}) {
		t.Errorf("après l'image : %+v", got)
	}
	f, _ = g.user.Load()
	if len(f.Entries()) != 2 || f.Entries()[0].Title() != "Étranger" || f.Entries()[0].Icon() != "" ||
		!strings.HasSuffix(f.Entries()[1].Icon(), "2147483656_icon.png") {
		t.Errorf("raccourcis : %v, icône %q", g.titles(), f.Entries()[1].Icon())
	}
}

func TestSteamFollowsRename(t *testing.T) {
	g := newSteamRig(t)
	id := g.add("Jeu.wsquashfs", "Jeu")["appid"]
	rename := func(from, to string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"from": from, "to": to, "folder": false})
		g.call(200, "POST", "/v1/games/rename", string(body))
	}
	rename("Jeu", "Deux")
	if titles := g.titles(); !slices.Equal(titles, []string{"Jeu → Deux.wsquashfs"}) {
		t.Fatalf("renommé, Steam fermé : %v", titles)
	}
	stop := g.process(50, "steam", "steam")
	rename("Deux", "Trois")
	rename("Trois", "Quatre")
	if got := g.shortcuts(); len(got) != 1 || got[0].Name != "Quatre.wsquashfs" || got[0].Pending != "update" {
		t.Fatalf("renommé, Steam ouvert : %+v", got)
	}
	stop()
	g.s.steamResume()
	if titles := g.titles(); !slices.Equal(titles, []string{"Jeu → Quatre.wsquashfs"}) {
		t.Errorf("après fermeture : %v", titles)
	}
	if got := g.shortcuts(); float64(got[0].AppID) != id {
		t.Errorf("numéro changé : %d", got[0].AppID)
	}
}

func TestSteamRefusals(t *testing.T) {
	g := newSteamRig(t)
	for body, code := range map[string]int{
		"pas du json": 400,
		`{"name":"../Jeu.wsquashfs","title":"x"}`:                             400,
		`{"name":"/etc/Jeu.pc","title":"x"}`:                                  400,
		`{"name":"Jeu.exe","title":"x"}`:                                      400,
		`{"name":"Je\"u.wsquashfs","title":"x"}`:                              400,
		`{"name":"$(id).wsquashfs","title":"x"}`:                              400,
		`{"name":"Jeu.wsquashfs","title":"  "}`:                               400,
		`{"name":"Jeu.wsquashfs","title":"a\nb"}`:                             400,
		`{"name":"Absent.wsquashfs","title":"x"}`:                             404,
		`{"name":"Absent.pc","title":"x"}`:                                    404,
		`{"name":"Jeu.wsquashfs","title":"` + strings.Repeat("x", 201) + `"}`: 400,
	} {
		g.call(code, "POST", "/v1/steam/shortcut", body)
	}
	g.call(404, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=cover", steamPNG) // pas encore dans Steam
	g.add("Jeu.wsquashfs", "Jeu")
	g.call(400, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=../x", steamPNG)
	g.call(400, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=cover", "<svg/>")
	g.call(400, "DELETE", "/v1/steam/shortcut?name=x", "")
	if rec := g.req("PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=cover", []byte(steamPNG+strings.Repeat("x", steamArtMax)), nil); rec.Code != 413 {
		t.Errorf("image trop grande : %d", rec.Code)
	}
	for _, c := range [][2]string{{"GET", "/v1/steam"}, {"POST", "/v1/steam/shortcut"}, {"DELETE", "/v1/steam/shortcut"}, {"PUT", "/v1/steam/art"}, {"POST", "/v1/steam/restart"}} {
		if rec := do(g.h, c[0], c[1], "mauvais", ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%v sans jeton valide : %d", c, rec.Code)
		}
	}
	// Fichier abîmé : rien n'est écrit, la raison est dite.
	path := filepath.Join(g.user.Dir, "config/shortcuts.vdf")
	if err := os.WriteFile(path, []byte("abîmé"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.call(409, "POST", "/v1/steam/shortcut", `{"name":"Jeu.wsquashfs","title":"Jeu"}`)
	if b, _ := os.ReadFile(path); string(b) != "abîmé" {
		t.Error("fichier abîmé réécrit")
	}
	if v := g.call(200, "GET", "/v1/steam", ""); !strings.Contains(v["error"].(string), "illisible") {
		t.Errorf("raison absente : %v", v)
	}
	// Sans Steam.
	if err := os.RemoveAll(filepath.Join(g.home, ".local/share/Steam")); err != nil {
		t.Fatal(err)
	}
	if v := g.call(200, "GET", "/v1/steam", ""); v["present"] != false {
		t.Errorf("sans Steam : %v", v)
	}
	g.call(409, "POST", "/v1/steam/shortcut", `{"name":"Jeu.wsquashfs","title":"Jeu"}`)
	g.call(409, "POST", "/v1/steam/restart", "")
	if v := g.call(200, "DELETE", "/v1/steam/shortcut?name=Jeu.wsquashfs", ""); v["removed"] != false {
		t.Errorf("retrait sans Steam : %v", v)
	}
}

// steamScript : un faux steam.sh, qui note ses arguments ; -shutdown retire le processus, sinon il revient.
func (g *steamRig) steamScript(shutdown string) func() string {
	g.t.Helper()
	root := filepath.Join(g.home, ".local/share/Steam")
	log := filepath.Join(g.home, "steam.log")
	text := "#!/bin/sh\necho \"$*\" >>'" + log + "'\nif [ \"$1\" = -shutdown ]; then " + shutdown + "; else mkdir -p '" + steamProc + "/60'; echo steam >'" + steamProc + "/60/comm'; fi\n"
	if err := os.WriteFile(filepath.Join(root, "steam.sh"), []byte(text), 0o755); err != nil {
		g.t.Fatal(err)
	}
	return func() string { b, _ := os.ReadFile(log); return string(b) }
}

func TestSteamRestart(t *testing.T) {
	g := newSteamRig(t)
	oldClose, oldReturn, oldStart := steamCloseWait, steamReturnWait, steamStartWait
	t.Cleanup(func() { steamCloseWait, steamReturnWait, steamStartWait = oldClose, oldReturn, oldStart })
	steamCloseWait, steamReturnWait, steamStartWait = 10*time.Second, 20*time.Millisecond, 10*time.Second
	idle := func() {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); g.call(200, "GET", "/v1/steam", "")["restarting"] == true; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("redémarrage sans fin")
			}
		}
	}
	// Un jeu en cours : refus, Steam n'est pas touché.
	log := g.steamScript("rm -rf '" + steamProc + "/50'")
	g.process(50, "steam", "/x/steam", "-silent")
	endGame := g.process(51, "reaper", "reaper", "SteamLaunch", "AppId=1")
	g.call(409, "POST", "/v1/steam/restart", "")
	endGame()
	g.s.env.Playing = func() []Playing { return []Playing{{Game: "Jeu", Since: 1}} }
	g.call(409, "POST", "/v1/steam/restart", "")
	g.s.env.Playing = nil
	if log() != "" {
		t.Fatalf("Steam sollicité pendant un jeu : %q", log())
	}
	// Fermé, demandes faites, relancé avec ses arguments.
	g.add("Jeu.wsquashfs", "Jeu")
	if v := g.call(200, "POST", "/v1/steam/restart", ""); v["closed"] != true || v["relaunch"] != true {
		t.Fatalf("redémarrage : %v", v)
	}
	if titles := g.titles(); !slices.Equal(titles, []string{"Jeu → Jeu.wsquashfs"}) {
		t.Errorf("demande faite Steam fermé : %v", titles)
	}
	idle()
	if log() != "-shutdown\n-silent\n" {
		t.Errorf("commandes de Steam : %q", log())
	}
	if v := g.call(200, "GET", "/v1/steam", ""); v["running"] != true || v["error"] != "" {
		t.Errorf("après relance : %v", v)
	}
	_ = os.RemoveAll(filepath.Join(steamProc, "60"))
	// Steam fermé : rien à fermer, rien à relancer.
	if v := g.call(200, "POST", "/v1/steam/restart", ""); v["closed"] != false || v["relaunch"] != false {
		t.Errorf("Steam déjà fermé : %v", v)
	}
	// Steam qui ne se ferme pas : dit, et rien n'est écrit.
	steamCloseWait = 200 * time.Millisecond
	g.steamScript("true")
	dead := g.process(50, "steam", "/x/steam")
	g.add("Jeu.wsquashfs", "Autre")
	g.call(504, "POST", "/v1/steam/restart", "")
	if titles := g.titles(); !slices.Equal(titles, []string{"Jeu → Jeu.wsquashfs"}) {
		t.Errorf("écrit Steam ouvert : %v", titles)
	}
	if !slices.Equal(g.terminated, []int{50}) {
		t.Errorf("SIGTERM : %v, attendu une fois à Steam", g.terminated)
	}
	dead()
}

func TestSteamCollection(t *testing.T) {
	g := newSteamRig(t)
	if err := os.Mkdir(filepath.Join(g.dir, "Autre.pc"), 0o755); err != nil {
		t.Fatal(err)
	}
	appid := func(v map[string]any) uint32 { return uint32(v["appid"].(float64)) }
	want := func(when string, ids ...uint32) {
		t.Helper()
		if got, ok := g.shelf(); !ok || !slices.Equal(got, ids) {
			t.Fatalf("%s : %v (collection : %v), attendu %v", when, got, ok, ids)
		}
	}
	a := appid(g.add("Jeu.wsquashfs", "Jeu"))
	want("ajout, Steam fermé", a)
	// Steam ouvert : rien n'est écrit, la collection suit à sa fermeture.
	stop := g.process(50, "steam", "steam")
	b := appid(g.add("Autre.pc", "Autre"))
	want("ajout, Steam ouvert", a)
	stop()
	g.s.steamResume()
	want("Steam fermé", a, b)
	// Sorti de la collection à la main : une image ou un renommage ne l'y remet pas.
	if err := g.user.Collect(nil, []uint32{a}); err != nil {
		t.Fatal(err)
	}
	g.call(200, "PUT", "/v1/steam/art?name=Jeu.wsquashfs&kind=icon", steamPNG)
	g.call(200, "POST", "/v1/games/rename", `{"from":"Jeu","to":"Deux","folder":false}`)
	want("image et renommage", b)
	g.call(200, "DELETE", "/v1/steam/shortcut?name=Autre.pc", "")
	want("retrait")
	// Fichier de Steam inconnu : le jeu est ajouté quand même, la raison est dite jusqu'au prochain ajout réussi.
	path := filepath.Join(g.user.Dir, "config/localconfig.vdf")
	good, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte("abîmé"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := g.add("Autre.pc", "Autre"); v["state"] != "done" || len(g.titles()) != 2 {
		t.Fatalf("ajout : %v %v", v, g.titles())
	}
	g.call(200, "PUT", "/v1/steam/art?name=Autre.pc&kind=icon", steamPNG)
	if v := g.call(200, "GET", "/v1/steam", ""); !strings.Contains(v["error"].(string), "collection « WSquash »") {
		t.Errorf("raison absente : %v", v)
	}
	if data, _ := os.ReadFile(path); string(data) != "abîmé" {
		t.Error("fichier inconnu réécrit")
	}
	if err := os.WriteFile(path, good, 0o644); err != nil {
		t.Fatal(err)
	}
	g.add("Autre.pc", "Autre")
	want("ajout refait", b)
	if v := g.call(200, "GET", "/v1/steam", ""); v["error"] != "" {
		t.Errorf("raison gardée : %v", v)
	}
}

// Steam ouvert entre le contrôle et l'écriture : rien n'est écrit, la demande reste.
func TestSteamOpenedJustBeforeWriting(t *testing.T) {
	g := newSteamRig(t)
	id := uint32(g.add("Jeu.wsquashfs", "Jeu")["appid"].(float64))
	if err := g.user.Collect(nil, []uint32{id}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Jeu", "Autre titre"} { // même titre : seule la collection serait écrite
		st, err := g.s.steamOpen()
		if err != nil {
			t.Fatal(err)
		}
		st.pending[filepath.Join(g.dir, "Jeu.wsquashfs")] = steamRequest{Title: title}
		if err := steamSavePending(st.pending); err != nil {
			t.Fatal(err)
		}
		stop := g.process(50, "steam", "steam")
		if err := st.apply(); !errors.Is(err, errSteamOpen) {
			t.Errorf("%s : %v", title, err)
		}
		if got, _ := g.shelf(); len(got) != 0 || !slices.Equal(g.titles(), []string{"Jeu → Jeu.wsquashfs"}) || len(steamLoadPending()) != 1 {
			t.Errorf("%s : écrit Steam ouvert : %v %v", title, got, g.titles())
		}
		stop()
	}
}
