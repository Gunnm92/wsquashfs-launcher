package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestGamesOthers : la liste rend les jeux de tous les systèmes du dossier roms déclaré, sans ceux du
// dossier d'installation, et n'est relue que sur demande ou après un changement de dossier.
func TestGamesOthers(t *testing.T) {
	g := newGamesRig(t)
	old := gamesOthersScan
	t.Cleanup(func() { gamesOthersScan = old })
	var reads atomic.Int32
	gamesOthersScan = func(roms []string, dir string) []gameOther { reads.Add(1); return old(roms, dir) }
	roms := filepath.Join(realTempDir(t), "roms")
	mkImages(t, filepath.Join(roms, "win"), 3)
	mkImages(t, filepath.Join(roms, "segaalls"), 1)
	mkImages(t, filepath.Join(roms, "segaalls", "videos"), 1) // trop bas
	mkImages(t, filepath.Join(roms, ".cache"), 1)
	mkImages(t, filepath.Join(roms, "pinballfx3", "PinballFX3.pc"), 1) // contenu non parcouru
	if err := os.WriteFile(filepath.Join(roms, "segaalls", "Converti.squashfs"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(roms, "win"), filepath.Join(roms, "lien")); err != nil {
		t.Fatal(err)
	}
	g.config([]string{roms, filepath.Join(roms, "pinballfx3")}, "") // dossiers imbriqués : une seule fois

	check := func(step, query, system string, want []string, n int32) {
		t.Helper()
		reads.Store(0)
		list := decodeGames(t, g.req("GET", "/v1/games/list"+query, nil, nil))
		var got []string
		for _, o := range list["others"].([]any) {
			entry := o.(map[string]any)
			got = append(got, entry["system"].(string)+"/"+entry["name"].(string))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || list["system"] != system {
			t.Errorf("%s : %v (système %v), attendu %v (%s)", step, got, list["system"], want, system)
		}
		if reads.Load() != n {
			t.Errorf("%s : %d lectures, attendu %d", step, reads.Load(), n)
		}
	}
	all := []string{"pinballfx3/PinballFX3.pc", "segaalls/jeu.wsquashfs"}
	check("première demande", "", "win", all, 1)
	check("relecture périodique", "", "win", all, 0)
	if err := os.Remove(filepath.Join(roms, "segaalls", "jeu.wsquashfs")); err != nil {
		t.Fatal(err)
	}
	check("converti, relecture périodique", "", "win", all, 0)
	check("converti, sur demande", "?refresh=1", "win", all[:1], 1)
	g.config([]string{roms}, filepath.Join(roms, "segaalls"))
	check("autre dossier d'installation", "", "segaalls",
		append([]string{all[0]}, "win/jeu.wsquashfs", "win/jeux.wsquashfs", "win/jeuxx.wsquashfs"), 1)
	g.config([]string{filepath.Join(roms, "win")}, "")
	check("dossier roms = dossier d'installation", "", "win", nil, 1)
	g.config([]string{filepath.Dir(roms)}, "")
	check("images deux niveaux plus bas", "", "roms", nil, 1)
}

// TestGamesOthersLent : un NAS lent ne retient pas la liste ; son résultat sert à la suivante.
func TestGamesOthersLent(t *testing.T) {
	g := newGamesRig(t)
	oldScan, oldWait := gamesOthersScan, gamesOthersWait
	t.Cleanup(func() { gamesOthersScan, gamesOthersWait = oldScan, oldWait })
	gamesOthersWait = 10 * time.Millisecond
	release := make(chan struct{})
	gamesOthersScan = func([]string, string) []gameOther { <-release; return []gameOther{{"segaalls", "Jeu.wsquashfs"}} }
	body := func(query string) string {
		t.Helper()
		start := time.Now()
		rec := g.req("GET", "/v1/games/list"+query, nil, nil)
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("liste retenue %s", d)
		}
		return rec.Body.String()
	}
	for _, q := range []string{"", "?refresh=1"} {
		if b := body(q); !strings.Contains(b, `"others":[]`) || !strings.Contains(b, "Jeu.wsquashfs") {
			t.Fatalf("pendant la lecture : %s", b)
		}
	}
	close(release)
	for deadline := time.Now().Add(2 * time.Second); !strings.Contains(body(""), `"system":"segaalls"`); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("résultat jamais rendu")
		}
	}
}
