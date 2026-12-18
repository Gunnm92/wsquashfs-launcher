package savesync

// Contexte d'un jeu : tout ce qui est rangé par jeu (couche saves/<clé>, .images, .work, copie de
// travail cacheDir/wine, mise de côté du mode copy, état de synchro, copies de secours) porte la clé
// du jeu, son nom technique (TechName), pour qu'un nom d'image retouché (casse, tirets, accents,
// crochets) ne perde pas son contexte. Le fichier d'identité saves/.games/<clé>.json garde le nom
// d'affichage et le numéro Steam.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Identity : fichier d'identité d'un contexte (saves/.games/<clé>.json).
type Identity struct {
	Name   string `json:"name"`             // nom d'affichage : le dernier nom donné (image lancée)
	AppID  string `json:"appid,omitempty"`  // numéro Steam, s'il est connu
	System string `json:"system,omitempty"` // système de l'image (roms/<système>/)
}

// identityDir : dossier des fichiers d'identité (caché : jamais pris pour un jeu).
func (s *Syncer) identityDir() string {
	return filepath.Join(s.env.SavesDir, ".games")
}

// LoadIdentity : identité du contexte key ; faux si absente, illisible ou clé invalide.
func (s *Syncer) LoadIdentity(key string) (Identity, bool) {
	if !ValidGame(key) {
		return Identity{}, false
	}
	data, err := os.ReadFile(filepath.Join(s.identityDir(), key+".json"))
	if err != nil {
		return Identity{}, false
	}
	var id Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return Identity{}, false
	}
	return id, true
}

// SaveIdentity : enregistre l'identité du contexte key, par écriture atomique.
func (s *Syncer) SaveIdentity(key string, id Identity) error {
	if !ValidGame(key) {
		return fmt.Errorf("identité refusée : %q", key)
	}
	if err := os.MkdirAll(s.identityDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return fmt.Errorf("encodage de l'identité : %w", err)
	}
	path := filepath.Join(s.identityDir(), key+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// identities : identités enregistrées, par clé.
func (s *Syncer) identities() map[string]Identity {
	entries, _ := os.ReadDir(s.identityDir())
	out := map[string]Identity{}
	for _, e := range entries {
		key, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() {
			continue
		}
		if id, ok := s.LoadIdentity(key); ok {
			out[key] = id
		}
	}
	return out
}

// ContextKey : clé du contexte du jeu name (nom de l'image, sans .wsquashfs), de système system
// ("" ou "win" : sans préfixe) et de numéro Steam appid ("" : inconnu). Rattachement : 1) le seul
// contexte qui porte ce numéro ; 2) le contexte du nom technique si son numéro est inconnu ou le
// même ; 3) sinon un nouveau contexte <nom technique><numéro> (signalé). L'identité est ensuite mise
// à jour (Name = name). notes : lignes à journaliser (conflit de numéro, identité non écrite).
//
// L'appelant tient le verrou du jeu (celui du lancement et de la synchro).
func (s *Syncer) ContextKey(name, system, appid string) (key string, notes []string) {
	if _, err := strconv.ParseUint(appid, 10, 64); err != nil || appid == "480" { // 480 : numéro bouche-trou
		appid = ""
	}
	key, notes = s.resolveKey(name, system, appid)
	old, _ := s.LoadIdentity(key)
	id := Identity{Name: name, AppID: old.AppID, System: system}
	if appid != "" {
		id.AppID = appid
	}
	if id != old {
		if err := s.SaveIdentity(key, id); err != nil {
			notes = append(notes, fmt.Sprintf("identité de %s non écrite : %v", key, err))
		}
	}
	return key, notes
}

// resolveKey : rattachement d'un jeu à son contexte (voir ContextKey).
func (s *Syncer) resolveKey(name, system, appid string) (string, []string) {
	ids := s.identities()
	if appid != "" {
		var match []string
		for k, id := range ids {
			if id.AppID == appid {
				match = append(match, k)
			}
		}
		if len(match) == 1 {
			return match[0], nil
		}
	}
	tech := TechName(name, system)
	id, ok := ids[tech]
	if !ok || id.AppID == "" || appid == "" || id.AppID == appid {
		return tech, nil
	}
	key := tech + appid
	return key, []string{fmt.Sprintf("numéro Steam %s différent de %s (%s) : nouveau contexte %s", appid, tech, id.AppID, key)}
}

// NameKey : clé du contexte d'un nom reçu sans image (ligne de commande, agent, synchro) : le nom
// lui-même s'il est déjà une clé dont le contexte existe ; sinon le contexte dont l'identité porte ce
// nom ; sinon son nom technique. C'est aussi sous elle qu'un lancement verrouille et monte le jeu.
// Les noms dossier: et switch: (et les noms invalides, refusés plus loin) sont rendus tels quels.
func (s *Syncer) NameKey(name string) string {
	if strings.HasPrefix(name, syncDirPrefix) || strings.HasPrefix(name, syncSwitchPrefix) || !ValidGame(name) {
		return name
	}
	if TechName(name, "") == name {
		if _, ok := s.LoadIdentity(name); ok || isDirPath(filepath.Join(s.env.SavesDir, name)) {
			return name
		}
	}
	ids := s.identities()
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if ids[k].Name == name {
			return k
		}
	}
	return TechName(name, "")
}

// SystemOf : système d'une image ou d'un dossier de jeu, d'après roms/<système>/ ; "" hors d'un
// dossier roms/ (aucun préfixe, comme win).
func SystemOf(p string) string {
	dir := filepath.Dir(strings.TrimSuffix(p, "/"))
	if filepath.Base(filepath.Dir(dir)) != "roms" {
		return ""
	}
	return filepath.Base(dir)
}

// SavedKey : clé du contexte sauvegardé d'un nom reçu : à nom d'affichage égal, celui qui a des
// sauvegardes (couche de l'overlay, copie de travail ou mise de côté du mode copy).
func (s *Syncer) SavedKey(name string) string {
	return s.KeyAmong(name, func(key string) bool {
		return ValidGame(key) && (isDirPath(filepath.Join(s.env.SavesDir, key)) || isDirPath(s.UsersDir(key)))
	})
}

// KeyAmong : clé d'un nom reçu (NameKey) parmi les contextes que has reconnaît. Plusieurs contextes
// peuvent porter le même nom d'affichage (image d'un système et copie installée hors de roms/) : si
// has refuse la clé de NameKey, le seul homonyme reconnu la remplace ; s'il y en a plusieurs, aucun
// choix n'est fait à la place de l'utilisateur.
func (s *Syncer) KeyAmong(name string, has func(key string) bool) string {
	key := s.NameKey(name)
	if has(key) {
		return key
	}
	var match []string
	for k, id := range s.identities() {
		if id.Name == name && has(k) {
			match = append(match, k)
		}
	}
	if len(match) == 1 {
		return match[0]
	}
	return key
}
