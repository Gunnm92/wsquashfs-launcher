package agent

// Tests de versions.go : GAME_VERSION= des jeux installés, dans GET /v1/games/list.

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// versionReader : faux lecteur de GAME_VERSION, qui compte ses lectures et peut être retenu.
type versionReader struct {
	mu    sync.Mutex
	reads map[string]int
	say   map[string]string
	gate  chan struct{} // non nil : chaque lecture attend sa fermeture
}

func (v *versionReader) read(path string) string {
	if v.gate != nil {
		<-v.gate
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.reads[filepath.Base(path)]++
	return v.say[filepath.Base(path)]
}

func (v *versionReader) count(name string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.reads[name]
}

func (v *versionReader) set(name, version string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.say[name] = version
}

func versionsRig(t *testing.T) (*gamesRig, *versionReader, string) {
	t.Helper()
	g := newGamesRig(t)
	v := &versionReader{reads: map[string]int{}, say: map[string]string{}}
	g.s.env.GameVersion = v.read
	dir := g.setDir("jeux")
	if err := os.WriteFile(filepath.Join(dir, "Jeu.wsquashfs"), []byte("hsqs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "Dossier.pc"), 0o755); err != nil {
		t.Fatal(err)
	}
	v.set("Jeu.wsquashfs", "1.4.0")
	return g, v, dir
}

// versions : nom → version de la liste ; un jeu sans champ version n'y est pas.
func (g *gamesRig) versions() map[string]string {
	g.t.Helper()
	list := decodeGames(g.t, g.req("GET", "/v1/games/list", nil, nil))
	if list["versions"] != true {
		g.t.Fatalf("versions = %v", list["versions"])
	}
	out := map[string]string{}
	for _, key := range []string{"games", "folders"} {
		for _, e := range list[key].([]any) {
			entry := e.(map[string]any)
			if version, ok := entry["version"].(string); ok {
				out[entry["name"].(string)] = version
			}
		}
	}
	return out
}

// waitVersion : relit la liste jusqu'à ce que le jeu ait cette version.
func (g *gamesRig) waitVersion(name, want string) {
	g.t.Helper()
	var got map[string]string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		got = g.versions()
		if v, ok := got[name]; ok && v == want {
			return
		}
	}
	g.t.Fatalf("version de %s = %v, %q attendu", name, got, want)
}

// TestGamesVersions : image et dossier lus une fois, "" quand elle n'est pas renseignée.
func TestGamesVersions(t *testing.T) {
	g, v, _ := versionsRig(t)
	g.waitVersion("Jeu.wsquashfs", "1.4.0")
	g.waitVersion("Dossier.pc", "")
	for range 5 {
		g.versions()
	}
	if n := v.count("Jeu.wsquashfs"); n != 1 {
		t.Errorf("%d lectures de l'image, 1 attendue", n)
	}
}

// TestGamesVersionsSansAttente : la liste est rendue pendant la lecture, sans champ version.
func TestGamesVersionsSansAttente(t *testing.T) {
	g, v, _ := versionsRig(t)
	v.gate = make(chan struct{})
	if got := g.versions(); len(got) != 0 {
		t.Errorf("versions avant la lecture = %v", got)
	}
	close(v.gate)
	g.waitVersion("Jeu.wsquashfs", "1.4.0")
}

// TestGamesVersionsRelues : image remplacée, surcharge .autorun posée, autorun.cmd d'un dossier modifié.
func TestGamesVersionsRelues(t *testing.T) {
	g, v, dir := versionsRig(t)
	g.waitVersion("Jeu.wsquashfs", "1.4.0")
	g.waitVersion("Dossier.pc", "")

	v.set("Jeu.wsquashfs", "1.5.0")
	if err := os.WriteFile(filepath.Join(dir, "Jeu.wsquashfs"), []byte("hsqs-plus-longue"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.waitVersion("Jeu.wsquashfs", "1.5.0")

	v.set("Jeu.wsquashfs", "1.6.0")
	if err := os.WriteFile(filepath.Join(dir, "Jeu.wsquashfs.autorun"), []byte("GAME_VERSION=1.6.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.waitVersion("Jeu.wsquashfs", "1.6.0")

	v.set("Dossier.pc", "2.0")
	if err := os.WriteFile(filepath.Join(dir, "Dossier.pc", "autorun.cmd"), []byte("GAME_VERSION=2.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.waitVersion("Dossier.pc", "2.0")
}

// TestGamesVersionsOubliees : un jeu supprimé ne reste pas en mémoire.
func TestGamesVersionsOubliees(t *testing.T) {
	g, _, dir := versionsRig(t)
	g.waitVersion("Jeu.wsquashfs", "1.4.0")
	if err := os.Remove(filepath.Join(dir, "Jeu.wsquashfs")); err != nil {
		t.Fatal(err)
	}
	g.versions()
	g.s.gamesMu.Lock()
	defer g.s.gamesMu.Unlock()
	if _, ok := g.s.versions[filepath.Join(dir, "Jeu.wsquashfs")]; ok {
		t.Error("version gardée après la suppression")
	}
}

// TestGamesVersionsSansLecteur : sans lecteur (Env.GameVersion absent), ni version ni lecture.
func TestGamesVersionsSansLecteur(t *testing.T) {
	g := newGamesRig(t)
	if list := decodeGames(t, g.req("GET", "/v1/games/list", nil, nil)); list["versions"] != false {
		t.Errorf("versions = %v", list["versions"])
	}
}
