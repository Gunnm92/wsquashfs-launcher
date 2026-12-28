package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestNvidiaCachePerGame : chaque jeu a son dossier. Dans un dossier commun, le pilote mélange les jeux
// dans les mêmes fichiers : toujours récent, il n'était jamais retiré (28 Go sur SteamBox, 29/12).
func TestNvidiaCachePerGame(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	for _, k := range []string{"__GL_SHADER_DISK_CACHE_PATH", "__GL_SHADER_DISK_CACHE_SIZE", "__GL_SHADER_DISK_CACHE_SKIP_CLEANUP",
		"DXVK_STATE_CACHE_PATH", "VKD3D_SHADER_CACHE_PATH", "DXVK_LOG_LEVEL", "VKD3D_DEBUG", "WINE_MONO_OVERRIDES",
		"WINE_FULLSCREEN_FSR", "DISABLE_DXVK_NVAPI_VKREFLEX"} {
		t.Setenv(k, "")
	}
	launch.hasNvidia, launch.vkreflexOn = "1", "0"
	for _, key := range []string{"tekken8", "splitfiction"} {
		launch.saveKey = key
		configureGpuEnv()
		want := filepath.Join(conf.cacheDir, "shaders", "nvidia", key)
		if got := os.Getenv("__GL_SHADER_DISK_CACHE_PATH"); got != want || !isDirPath(want) {
			t.Errorf("%s : cache %q, voulu %q (créé : %v)", key, got, want, isDirPath(want))
		}
	}
}

// TestPruneNvidiaCache : au-delà de la limite, les caches des jeux les plus anciennement joués partent
// entiers, jusqu'à repasser dessous ; jamais un cache récent, ni rien sous la limite.
func TestPruneNvidiaCache(t *testing.T) {
	const day = 24 * time.Hour
	cases := []struct {
		name  string
		limit int64
		want  []string // caches restants
		n     int
		freed int64
	}{
		{"sous la limite", 1000, []string{"ancien", "moyen", "recent", "vieux"}, 0, 0},
		{"le plus ancien suffit", 900, []string{"ancien", "moyen", "recent"}, 1, 100},
		{"jusqu'à repasser sous la limite", 750, []string{"moyen", "recent"}, 2, 300},
		{"un cache récent reste, même au-dessus", 10, []string{"recent"}, 3, 600},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			add := func(app string, size int, age time.Duration) {
				t.Helper()
				sub := filepath.Join(dir, app, "GLCache", "3d91", "pilote")
				if err := os.MkdirAll(sub, 0o755); err != nil {
					t.Fatal(err)
				}
				// Un fichier ancien à côté du plus récent : c'est le plus récent qui compte.
				for name, a := range map[string]time.Duration{"a.toc": age + 60*day, "a.bin": age} {
					p := filepath.Join(sub, name)
					data := make([]byte, size)
					if name == "a.toc" {
						data = nil
					}
					if err := os.WriteFile(p, data, 0o644); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(p, time.Now(), time.Now().Add(-a)); err != nil {
						t.Fatal(err)
					}
				}
			}
			add("recent", 400, 2*day)
			add("moyen", 300, 20*day)
			add("ancien", 200, 30*day)
			add("vieux", 100, 40*day)

			n, freed := pruneNvidiaCache(dir, c.limit, 14*day)
			var left []string
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				left = append(left, e.Name())
			}
			if !slices.Equal(left, c.want) || n != c.n || freed != c.freed {
				t.Errorf("reste %v, %d retirés, %d octets ; voulu %v, %d, %d", left, n, freed, c.want, c.n, c.freed)
			}
		})
	}
	if n, freed := pruneNvidiaCache(filepath.Join(t.TempDir(), "absent"), 0, 0); n != 0 || freed != 0 {
		t.Errorf("dossier absent : %d, %d", n, freed)
	}
}
