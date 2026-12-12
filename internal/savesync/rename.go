package savesync

// Renommage d'un jeu : quand le nom d'un jeu change, son contexte (saves/<clé>, identité, état de
// synchro par pair, archives --erase) passe de la clé de l'ancien nom à celle du nouveau.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// ErrContextExists : le nouveau nom a déjà son propre contexte ; rien n'est déplacé.
var ErrContextExists = errors.New("contexte déjà présent sous la nouvelle clé")

// RenameResult : clés avant et après le renommage, et si des fichiers ont été déplacés.
type RenameResult struct {
	FromKey, ToKey string
	Moved          bool
}

// rename : un déplacement prévu (src -> dst).
type rename struct{ src, dst string }

// RenameContext : déplace le contexte du jeu from vers le nom to (noms de jeu, sans extension).
// Un jeu Steam (identité avec numéro Steam) garde sa clé : seul son nom d'affichage change. Sinon la
// clé est TechName(to, système) ; toutes les collisions sont vérifiées avant le premier déplacement.
// backupDir : dossier des archives --erase ("" : non traité).
func (s *Syncer) RenameContext(from, to, backupDir string) (RenameResult, error) {
	fromKey := s.NameKey(from)
	if !ValidGame(fromKey) {
		return RenameResult{}, fmt.Errorf("nom de jeu invalide : %q", from)
	}
	id, hasID := s.LoadIdentity(fromKey)
	res := RenameResult{FromKey: fromKey, ToKey: fromKey}
	if id.AppID != "" {
		// Jeu Steam : la clé ne change pas, seul le nom d'affichage suit.
		return res, s.renameIdentity(fromKey, id, to)
	}
	toKey := TechName(to, id.System)
	res.ToKey = toKey
	if toKey == fromKey {
		if hasID {
			return res, s.renameIdentity(fromKey, id, to)
		}
		return res, nil
	}

	moves, err := s.contextMoves(fromKey, toKey, backupDir)
	if err != nil {
		return res, err
	}
	for _, m := range moves {
		if err := os.Rename(m.src, m.dst); err != nil {
			return res, fmt.Errorf("déplacement de %s : %w", m.src, err)
		}
	}
	if hasID {
		// Le fichier d'identité a déjà été déplacé : on y écrit le nouveau nom.
		id.Name = to
		if err := s.SaveIdentity(toKey, id); err != nil {
			return res, fmt.Errorf("identité de %s : %w", toKey, err)
		}
	}
	res.Moved = len(moves) > 0
	return res, nil
}

// renameIdentity : met le nom d'affichage d'une identité à jour (rien si l'identité est absente).
func (s *Syncer) renameIdentity(key string, id Identity, to string) error {
	if id.Name == to {
		return nil
	}
	id.Name = to
	return s.SaveIdentity(key, id)
}

// contextMoves : les déplacements du contexte fromKey vers toKey (ceux qui existent), après
// vérification qu'aucune cible n'est déjà occupée.
func (s *Syncer) contextMoves(fromKey, toKey, backupDir string) ([]rename, error) {
	var moves []rename
	add := func(src, dst string) error {
		if _, err := os.Lstat(src); err != nil {
			return nil // rien à déplacer
		}
		if _, err := os.Lstat(dst); err == nil {
			return fmt.Errorf("%w : %s", ErrContextExists, dst)
		}
		moves = append(moves, rename{src, dst})
		return nil
	}
	if err := add(filepath.Join(s.env.SavesDir, fromKey), filepath.Join(s.env.SavesDir, toKey)); err != nil {
		return nil, err
	}
	if err := add(filepath.Join(s.identityDir(), fromKey+".json"), filepath.Join(s.identityDir(), toKey+".json")); err != nil {
		return nil, err
	}
	peers, _ := os.ReadDir(s.StateRoot())
	for _, p := range peers {
		if !p.IsDir() {
			continue
		}
		if err := add(syncStatePath(s.StateRoot(), p.Name(), fromKey), syncStatePath(s.StateRoot(), p.Name(), toKey)); err != nil {
			return nil, err
		}
	}
	if backupDir != "" {
		re := regexp.MustCompile(`^` + regexp.QuoteMeta(fromKey) + `(-\d{8}-\d{6}(?:-\d+)?\.tar\.(?:zst|gz))$`)
		entries, _ := os.ReadDir(backupDir)
		for _, e := range entries {
			m := re.FindStringSubmatch(e.Name())
			if m == nil {
				continue
			}
			if err := add(filepath.Join(backupDir, e.Name()), filepath.Join(backupDir, toKey+m[1])); err != nil {
				return nil, err
			}
		}
	}
	return moves, nil
}
