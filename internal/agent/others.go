package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// gameOther : image ou dossier de jeu d'un dossier roms déclaré, hors du dossier d'installation
// (GET /v1/games/list, champ others). System : sous-dossier du dossier roms, "" directement dedans (rootSystem).
type gameOther struct {
	System string `json:"system"`
	Name   string `json:"name"`
}

// gamesOthersScan, gamesOthersWait : lecture des autres dossiers, et attente de la liste pendant
// qu'elle dure. Variables : remplacées dans les tests.
var (
	gamesOthersScan = scanOthers
	gamesOthersWait = 2 * time.Second
)

// isGameFolder : dossier de jeu `Jeu.pc`, lancé tel quel.
func isGameFolder(e os.DirEntry) bool {
	return e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), gamesFolderExt) && !strings.HasPrefix(e.Name(), ".")
}

// scanOthers : images et dossiers de jeu des dossiers roms et de leurs sous-dossiers directs, dir
// exclu. Pas plus bas : les dossiers de vidéos et de jaquettes d'une ludothèque comptent des centaines
// de milliers de fichiers. Les liens ne sont pas suivis, les dossiers cachés sont ignorés.
func scanOthers(roms []string, dir string) []gameOther {
	out := []gameOther{}
	seen := map[string]bool{dir: true}
	var read func(path, system string, deeper bool)
	read = func(path, system string, deeper bool) {
		entries, err := os.ReadDir(path)
		if err != nil {
			return
		}
		list := !seen[path]
		seen[path] = true
		for _, e := range entries {
			switch {
			case strings.HasPrefix(e.Name(), "."):
			case isGameFolder(e), e.Type().IsRegular() && strings.HasSuffix(e.Name(), gamesExt):
				if list {
					out = append(out, gameOther{System: system, Name: e.Name()})
				}
			case e.IsDir() && deeper:
				read(filepath.Join(path, e.Name()), e.Name(), false)
			}
		}
	}
	for _, root := range gamesRoots(roms) {
		read(root, rootSystem(root), true)
	}
	return out
}

// rootSystem : système d'un dossier roms déclaré, "" sauf s'il est lui-même roms/<système> (même
// déduction que le manager).
func rootSystem(root string) string {
	if filepath.Base(filepath.Dir(root)) == "roms" {
		return filepath.Base(root)
	}
	return ""
}

// gamesSystem : sous-dossier direct d'un dossier roms qui contient dir, ou rootSystem si dir est ce dossier.
func gamesSystem(roms []string, dir string) string {
	for _, root := range gamesRoots(roms) {
		if dir == root {
			return rootSystem(root)
		}
		if rel, err := filepath.Rel(root, dir); err == nil && filepath.IsLocal(rel) {
			return strings.Split(rel, string(filepath.Separator))[0]
		}
	}
	return ""
}

// gamesOthers : jeux hors du dossier d'installation. Le manager relit la liste toutes les 20 s :
// la lecture n'a lieu qu'à la première demande, quand les dossiers ont changé, ou sur demande
// (refresh). Elle tourne à part, une à la fois ; passé gamesOthersWait (NAS en veille), le dernier
// résultat connu est rendu, le nouveau sert à la demande suivante.
func (s *service) gamesOthers(ctx context.Context, roms []string, dir string, refresh bool) []gameOther {
	key := append(slices.Clone(roms), dir)
	known := func() bool { return s.othersKey != nil && slices.Equal(s.othersKey, key) }
	s.gamesMu.Lock()
	if s.othersReading == nil && (refresh || !known()) {
		done := make(chan struct{})
		s.othersReading = done
		go func() {
			list := gamesOthersScan(roms, dir)
			s.gamesMu.Lock()
			s.othersKey, s.others = key, list
			s.othersReading = nil
			s.gamesMu.Unlock()
			close(done)
		}()
	}
	running, wait := s.othersReading, refresh || !known()
	s.gamesMu.Unlock()
	if running != nil && wait {
		timer := time.NewTimer(gamesOthersWait)
		defer timer.Stop()
		select {
		case <-running:
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	s.gamesMu.Lock()
	defer s.gamesMu.Unlock()
	if !known() {
		return []gameOther{}
	}
	return s.others
}
