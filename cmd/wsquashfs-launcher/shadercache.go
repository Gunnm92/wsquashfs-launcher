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
	nvidiaCacheMax  = 20 << 30            // au-delà, les caches les plus anciens sont retirés
	nvidiaCacheKeep = 14 * 24 * time.Hour // jamais retiré si le pilote y a écrit depuis
)

// nvidiaCacheDir : dossier donné au pilote.
func nvidiaCacheDir() string { return conf.cacheDir + "/shaders/nvidia" }

// pruneNvidiaCache : ramène le cache sous limit en retirant des caches d'application entiers
// (GLCache/<application>), du plus anciennement écrit au plus récent. La date vient des fichiers : le
// pilote en ajoute presque à chaque partie, et la date de lecture manque sur un disque noatime.
// Retourne le nombre de caches retirés et la place libérée.
func pruneNvidiaCache(dir string, limit int64, keep time.Duration) (n int, freed int64) {
	type appCache struct {
		path string
		size int64
		last time.Time
	}
	var apps []appCache
	var total int64
	entries, _ := os.ReadDir(dir + "/GLCache")
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		a := appCache{path: filepath.Join(dir, "GLCache", e.Name())}
		_ = filepath.Walk(a.path, func(_ string, info os.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				a.size += info.Size()
				if info.ModTime().After(a.last) {
					a.last = info.ModTime()
				}
			}
			return nil
		})
		total += a.size
		apps = append(apps, a)
	}
	slices.SortFunc(apps, func(x, y appCache) int {
		return cmp.Or(x.last.Compare(y.last), cmp.Compare(x.path, y.path))
	})
	for _, a := range apps {
		if total <= limit || time.Since(a.last) < keep {
			break
		}
		if os.RemoveAll(a.path) != nil {
			continue
		}
		total -= a.size
		freed += a.size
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
