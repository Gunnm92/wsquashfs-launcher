package main

// Cache de shaders NVIDIA (cacheDir/shaders/nvidia, __GL_SHADER_DISK_CACHE_PATH). Le nettoyage du
// pilote est désactivé (il viderait le cache en cours de partie) : c'est le lanceur qui borne la
// taille, à la fin d'une partie et à --clean. Un cache retiré se reconstruit, au prix de saccades au
// prochain lancement : seuls les plus anciens partent, jamais ceux des dernières parties.

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"time"

	"wsquashfs-launcher/internal/ui"
)

const (
	nvidiaCacheMax  = 50 << 30            // au-delà, les caches les plus anciens sont retirés
	nvidiaCacheKeep = 30 * 24 * time.Hour // jamais retiré si le pilote y a écrit depuis
)

// nvidiaCacheDir : caches de tous les jeux.
func nvidiaCacheDir() string { return conf.cacheDir + "/shaders/nvidia" }

// nvidiaGameCache : cache du jeu de clé key, donné au pilote. Un dossier par jeu : dans un dossier
// commun, le pilote mélange les jeux dans les mêmes fichiers, et rien ne peut être retiré à part.
func nvidiaGameCache(key string) string { return filepath.Join(nvidiaCacheDir(), key) }

// pruneNvidiaCache : ramène le cache sous limit en retirant des caches de jeux entiers
// (dir/<clé>), du plus anciennement écrit au plus récent. La date vient des fichiers : le
// pilote en ajoute presque à chaque partie, et la date de lecture manque sur un disque noatime.
// Retourne le nombre de caches retirés et la place libérée.
func pruneNvidiaCache(dir string, limit int64, keep time.Duration) (n int, freed int64) {
	type gameCache struct {
		path string
		size int64
		last time.Time
	}
	var games []gameCache
	var total int64
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		g := gameCache{path: filepath.Join(dir, e.Name())}
		_ = filepath.Walk(g.path, func(_ string, info os.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				g.size += info.Size()
				if info.ModTime().After(g.last) {
					g.last = info.ModTime()
				}
			}
			return nil
		})
		total += g.size
		games = append(games, g)
	}
	slices.SortFunc(games, func(x, y gameCache) int {
		return cmp.Or(x.last.Compare(y.last), cmp.Compare(x.path, y.path))
	})
	for _, g := range games {
		if total <= limit || time.Since(g.last) < keep {
			break
		}
		if os.RemoveAll(g.path) != nil {
			continue
		}
		total -= g.size
		freed += g.size
		n++
	}
	return n, freed
}

// trimNvidiaCache : pruneNvidiaCache à la fin d'une partie, une ligne seulement s'il a servi.
func trimNvidiaCache() {
	if n, freed := pruneNvidiaCache(nvidiaCacheDir(), nvidiaCacheMax, nvidiaCacheKeep); n > 0 {
		ui.StatusLine(ui.OK, "Cache de shaders NVIDIA : "+ui.Plural(n, "ancien jeu retiré", "anciens jeux retirés")+", "+ui.SizeText(freed)+" libérés")
	}
}
