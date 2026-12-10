package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestPruneNvidiaCache : au-delà de la limite, les caches les plus anciennement écrits partent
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
				sub := filepath.Join(dir, "GLCache", app, "pilote")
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
			entries, _ := os.ReadDir(filepath.Join(dir, "GLCache"))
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
