package savesync

// Renommage d'un jeu : quand le nom d'un jeu change, son contexte (saves/<clé>, identité, état de
// synchro par pair, archives --erase) passe de la clé de l'ancien nom à celle du nouveau.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrContextExists : le nouveau nom a déjà son propre contexte ; rien n'est déplacé.
var ErrContextExists = errors.New("contexte déjà présent sous la nouvelle clé")

// RenameResult : clés avant et après le renommage, et si des fichiers ont été déplacés.
type RenameResult struct {
	FromKey, ToKey string
	Moved          bool
}

// renameStep : une étape du renommage, avec son annulation (appelée dans l'ordre inverse si une
// étape suivante échoue).
type renameStep struct {
	do   func() error
	undo func() error
}

// moveStep : déplacement d'un fichier ou dossier src vers dst, annulé par le déplacement inverse.
func moveStep(src, dst string) renameStep {
	return renameStep{
		do:   func() error { return os.Rename(src, dst) },
		undo: func() error { return os.Rename(dst, src) },
	}
}

// RenameContext : déplace le contexte du jeu from vers le nom to (noms de jeu, sans extension).
// Un jeu Steam (identité avec numéro Steam) garde sa clé : seul son nom d'affichage change. Sinon la
// clé est TechName(to, système) ; toutes les cibles sont vérifiées avant le premier déplacement, et
// un échec en cours de route annule les déplacements déjà faits.
// backupDir : dossier des archives --erase ("" : non traité).
func (s *Syncer) RenameContext(from, to, backupDir string) (RenameResult, error) {
	for _, n := range []string{from, to} {
		if strings.HasPrefix(n, syncDirPrefix) || strings.HasPrefix(n, syncSwitchPrefix) || !ValidGame(n) {
			return RenameResult{}, fmt.Errorf("nom de jeu refusé : %q", n)
		}
	}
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
	if !ValidGame(toKey) {
		return res, fmt.Errorf("clé refusée : %q", toKey)
	}
	res.ToKey = toKey
	if toKey == fromKey {
		if hasID {
			return res, s.renameIdentity(fromKey, id, to)
		}
		return res, nil
	}

	steps, err := s.contextSteps(fromKey, toKey, backupDir, hasID, id, to)
	if err != nil {
		return res, err
	}
	for i, st := range steps {
		if err := st.do(); err != nil {
			if rbErr := rollbackSteps(steps[:i]); rbErr != nil {
				return res, fmt.Errorf("renommage interrompu : %w ; annulation incomplète : %v", err, rbErr)
			}
			return res, fmt.Errorf("renommage interrompu : %w", err)
		}
	}
	res.Moved = len(steps) > 0
	return res, nil
}

// rollbackSteps : annule les étapes faites, de la dernière à la première.
func rollbackSteps(done []renameStep) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		if err := done[i].undo(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// renameIdentity : met le nom d'affichage d'une identité à jour (rien si l'identité est absente).
func (s *Syncer) renameIdentity(key string, id Identity, to string) error {
	if id.Name == to {
		return nil
	}
	id.Name = to
	return s.SaveIdentity(key, id)
}

// contextSteps : les étapes du renommage de fromKey vers toKey, ou aucune s'il n'y a rien à déplacer.
// Toutes les cibles sont vérifiées, qu'il y ait une source ou non : une cible occupée renvoie
// ErrContextExists. Ordre : dossier de saves, états de synchro, archives, puis identité (écrite sous
// la nouvelle clé avant que l'ancienne ne disparaisse).
func (s *Syncer) contextSteps(fromKey, toKey, backupDir string, hasID bool, id Identity, to string) ([]renameStep, error) {
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	var (
		steps    []renameStep
		anySrc   bool
		pendings [][2]string // déplacements (src, dst) des fichiers qui existent
	)
	check := func(src, dst string) error {
		if exists(dst) {
			return fmt.Errorf("%w : %s", ErrContextExists, dst)
		}
		if exists(src) {
			anySrc = true
			pendings = append(pendings, [2]string{src, dst})
		}
		return nil
	}
	savesSrc, savesDst := filepath.Join(s.env.SavesDir, fromKey), filepath.Join(s.env.SavesDir, toKey)
	identSrc, identDst := filepath.Join(s.identityDir(), fromKey+".json"), filepath.Join(s.identityDir(), toKey+".json")
	if err := check(savesSrc, savesDst); err != nil {
		return nil, err
	}
	if err := check(identSrc, identDst); err != nil {
		return nil, err
	}
	peers, _ := os.ReadDir(s.StateRoot())
	for _, p := range peers {
		if !p.IsDir() {
			continue
		}
		if err := check(syncStatePath(s.StateRoot(), p.Name(), fromKey), syncStatePath(s.StateRoot(), p.Name(), toKey)); err != nil {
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
			if err := check(filepath.Join(backupDir, e.Name()), filepath.Join(backupDir, toKey+m[1])); err != nil {
				return nil, err
			}
		}
	}
	if !anySrc {
		return nil, nil
	}
	for _, p := range pendings {
		if p[0] == identSrc {
			continue // l'identité suit l'écriture ci-dessous
		}
		steps = append(steps, moveStep(p[0], p[1]))
	}
	if hasID {
		newID := id
		newID.Name = to
		steps = append(steps,
			renameStep{
				do:   func() error { return s.SaveIdentity(toKey, newID) },
				undo: func() error { return os.Remove(identDst) },
			},
			renameStep{
				do:   func() error { return os.Remove(identSrc) },
				undo: func() error { return s.SaveIdentity(fromKey, id) },
			},
		)
	}
	return steps, nil
}
