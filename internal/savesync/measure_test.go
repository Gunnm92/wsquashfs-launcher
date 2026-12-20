package savesync

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// TestGameMeasureLeavesOutNoise : journaux et caches ne comptent ni dans la taille, ni dans la date,
// ni dans le contenu de la partie ; le profil unique devient syncProfileToken comme dans l'archive.
func TestGameMeasureLeavesOutNoise(t *testing.T) {
	users := t.TempDir()
	writeTree(t, users, map[string]string{
		"deck/AppData/LocalLow/Studio/Game/Save0.sav":                         "partie",
		"deck/AppData/Local/Epic Games/Bootstrapper/Logs/EOSBootstrapper.log": "journal du lancement",
		"deck/AppData/Local/Game/Saved/Game.upipelinecache":                   "cache",
	})
	tg := Target{Dir: users, game: true}
	files := tg.Files()
	got := tg.Game(files)
	if got.Size != int64(len("partie")) {
		t.Errorf("taille de la partie %d, attendue %d", got.Size, len("partie"))
	}
	sum := sha256.Sum256([]byte("partie"))
	want := hashLines([]string{"_profil_/AppData/LocalLow/Studio/Game/Save0.sav\x00" + hex.EncodeToString(sum[:]) + "\n"})
	if got.Content != want {
		t.Errorf("contenu %q, attendu %q (même calcul que le manager sur l'archive)", got.Content, want)
	}

	logOnly := t.TempDir()
	writeTree(t, logOnly, map[string]string{"deck/AppData/Local/Epic Games/Logs/a.log": "x"})
	lt := Target{Dir: logOnly, game: true}
	if m := lt.Game(lt.Files()); m.Size != 0 || m.Newest != 0 || m.Content != "" {
		t.Errorf("copie sans partie : %+v, attendu tout à zéro", m)
	}
}

// TestAheadIsTheSizeRule : la règle de la taille, comme ahead du manager.
func TestAheadIsTheSizeRule(t *testing.T) {
	cases := []struct {
		as, an, bs, bn int64
		want           int
	}{
		{0, 20, 29635, 10, -1}, // sans partie face à une partie
		{30000, 10, 7000, 20, 1},
		{9100, 20, 10000, 10, 1}, // à 10 % près : la plus récente
		{10000, 10, 9100, 20, -1},
		{100, 10, 100, 10, 0},
	}
	for _, c := range cases {
		if got := ahead(c.as, c.an, c.bs, c.bn); got != c.want {
			t.Errorf("ahead(%d, %d, %d, %d) = %d, attendu %d", c.as, c.an, c.bs, c.bn, got, c.want)
		}
	}
}
