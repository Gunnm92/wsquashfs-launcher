package agent

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestSetupRoms : --setup roms remplace les dossiers déclarés ; l'agent en marche les applique sans
// redémarrer et les machines associées restent. Un dossier refusé ne change rien.
func TestSetupRoms(t *testing.T) {
	g := newGamesRig(t)
	base := realTempDir(t)
	games := filepath.Join(base, "Games")
	mkImages(t, filepath.Join(games, "non-steam"), 2)
	mkImages(t, filepath.Join(games, "switch2"), 0)
	file := filepath.Join(base, "fichier")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dir := func() any {
		t.Helper()
		rec := g.req("GET", "/v1/games/list", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("liste : %d %s", rec.Code, rec.Body.String())
		}
		return decodeGames(t, rec)["dir"]
	}
	before, old := dir(), loadConfig().Roms

	for _, bad := range [][]string{{filepath.Join(base, "absent")}, {file}, {"/"}, {games, "/"}, {games, "yes"}} {
		if code := testServer().SetupRoms(bad); code != 1 {
			t.Errorf("--setup roms %v : code %d, attendu 1", bad, code)
		}
	}
	if code := testServer().SetupRoms(nil); code != 0 {
		t.Errorf("--setup roms : code %d", code)
	}
	if got := loadConfig().Roms; !slices.Equal(got, old) || dir() != before {
		t.Fatalf("dossiers changés par une commande refusée : %v", got)
	}

	if code := testServer().SetupRoms([]string{games}); code != 0 {
		t.Fatalf("--setup roms %s : code %d", games, code)
	}
	if got := dir(); got != filepath.Join(games, "non-steam") {
		t.Errorf("dossier d'installation : %v, attendu Games/non-steam", got)
	}
	if got := loadConfig().Machines; len(got) != 1 {
		t.Errorf("machines associées : %v", got)
	}
}
