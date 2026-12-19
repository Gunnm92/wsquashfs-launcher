package agent

import (
	"fmt"
	"os"
	"path/filepath"
)

// gameVersionEntry : GAME_VERSION= lue d'un jeu, tant que ses fichiers n'ont pas changé (stamp).
type gameVersionEntry struct {
	stamp   string
	version string
	read    bool // faux : lecture demandée, pas encore faite
}

// versionStamp : taille et date du jeu et des fichiers qui portent sa version (surcharge posée à
// côté, autorun.cmd d'un dossier de jeu, dont la date du dossier ne suit pas le contenu).
func versionStamp(path string) string {
	stamp := ""
	for _, p := range []string{path, path + ".autorun", filepath.Join(path, "autorun.cmd")} {
		if st, err := os.Stat(p); err == nil {
			stamp += fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
		}
		stamp += "|"
	}
	return stamp
}

// gamesVersions : version connue de chaque jeu de paths ; un jeu pas encore lu est absent. Le
// manager relit la liste toutes les 20 s : seuls les jeux nouveaux ou modifiés sont lus, à part et
// un à la fois, et servent à la demande suivante. Un jeu hors de paths est oublié.
func (s *service) gamesVersions(paths []string) map[string]string {
	out := map[string]string{}
	if s.env.GameVersion == nil {
		return out
	}
	stamps := make(map[string]string, len(paths))
	for _, p := range paths {
		stamps[p] = versionStamp(p)
	}
	s.gamesMu.Lock()
	defer s.gamesMu.Unlock()
	if s.versions == nil {
		s.versions = map[string]gameVersionEntry{}
	}
	for p := range s.versions {
		if _, ok := stamps[p]; !ok {
			delete(s.versions, p)
		}
	}
	todo := false
	for _, p := range paths {
		if e, ok := s.versions[p]; ok && e.stamp == stamps[p] {
			if e.read {
				out[p] = e.version
			} else {
				todo = true
			}
			continue
		}
		s.versions[p] = gameVersionEntry{stamp: stamps[p]}
		todo = true
	}
	if todo && !s.versionsReading {
		s.versionsReading = true
		go s.readVersions()
	}
	return out
}

// readVersions : lit les versions demandées, une à la fois, jusqu'à la dernière.
func (s *service) readVersions() {
	for {
		path, stamp := "", ""
		s.gamesMu.Lock()
		for p, e := range s.versions {
			if !e.read {
				path, stamp = p, e.stamp
				break
			}
		}
		if path == "" {
			s.versionsReading = false
			s.gamesMu.Unlock()
			return
		}
		s.gamesMu.Unlock()
		version := s.env.GameVersion(path)
		s.gamesMu.Lock()
		// Jeu oublié ou modifié pendant la lecture : résultat ignoré, il sera relu
		if e, ok := s.versions[path]; ok && e.stamp == stamp {
			s.versions[path] = gameVersionEntry{stamp: stamp, version: version, read: true}
		}
		s.gamesMu.Unlock()
	}
}
