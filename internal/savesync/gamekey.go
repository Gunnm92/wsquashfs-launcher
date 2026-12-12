package savesync

// Contexte d'un jeu : tout ce qui est rangé par jeu (couche saves/<clé>, .images, .work, copie de
// travail cacheDir/wine, mise de côté du mode copy, état de synchro, copies de secours) porte la clé
// du jeu, son nom technique (TechName), pour qu'un nom d'image retouché (casse, tirets, accents,
// crochets) ne perde pas son contexte. Le fichier d'identité saves/.games/<clé>.json garde le nom
// d'affichage et le numéro Steam. Les dossiers à l'ancien nom exact sont renommés vers la clé à la
// première rencontre ; rien n'est jamais effacé.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

// backupNameRe : copie de secours <jeu>-<date>[-N].tar.(zst|gz), même motif que le lanceur
// (cmd/wsquashfs-launcher/backup.go).
var backupNameRe = regexp.MustCompile(`^(.*)-(\d{8}-\d{6})(-\d+)?\.tar\.(zst|gz)$`)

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
// même ; 3) sinon un nouveau contexte <nom technique><numéro> (signalé). Les anciens dossiers dont
// le nom se simplifie en la clé y sont ensuite renommés, et l'identité est mise à jour (Name = name).
// notes : lignes à journaliser (renommages, doublons laissés, conflit de numéro).
//
// L'appelant tient le verrou du jeu (celui du lancement et de la synchro) : deux lanceurs ne
// migrent pas le même contexte en même temps.
func (s *Syncer) ContextKey(name, system, appid string) (key string, notes []string) {
	if _, err := strconv.ParseUint(appid, 10, 64); err != nil || appid == "480" { // 480 : numéro bouche-trou
		appid = ""
	}
	key, notes = s.resolveKey(name, system, appid)
	notes = append(notes, s.migrateTo(key, system)...)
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

// KeyOf : clé d'un nom reçu sans image (ligne de commande, agent) : le nom lui-même s'il a déjà son
// dossier (saves/<nom>, copie de travail ou mise de côté : un contexte pas encore migré est servi
// sous le nom que la liste a donné) ; sinon sa clé de rattachement (NameKey). Les noms dossier: et
// switch: sont rendus tels quels.
func (s *Syncer) KeyOf(name string) string {
	if strings.HasPrefix(name, syncDirPrefix) || strings.HasPrefix(name, syncSwitchPrefix) {
		return name
	}
	if !ValidGame(name) {
		return name // invalide tel quel : refusé plus loin (400), jamais ramené à un autre nom
	}
	for _, p := range []string{filepath.Join(s.env.SavesDir, name), filepath.Join(s.env.CacheDir, "wine", name), s.copyUsersStash(name)} {
		if isDirPath(p) {
			return name
		}
	}
	return s.NameKey(name)
}

// NameKey : clé du contexte auquel un nom se rattache, sans regarder un dossier à ce nom exact : le
// nom lui-même s'il est déjà une clé dont le contexte existe ; sinon le contexte dont l'identité porte
// ce nom ; sinon son nom technique. C'est sous elle qu'un lancement verrouille et monte le jeu.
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

// ── Migration des anciens dossiers ──────────────────────────────────────

// ctxMove : un élément du contexte à renommer. data : élément qui porte les sauvegardes (couche,
// copie de travail, mise de côté) ; un tel élément déjà présent sous la clé ne se partage pas.
type ctxMove struct {
	src, dst string
	data     bool
}

// contextMoves : éléments du contexte from et leur nom sous to. Les éléments fixes sont toujours
// listés (présents ou non) ; états de synchro et copies de secours seulement s'ils existent.
func (s *Syncer) contextMoves(from, to string) []ctxMove {
	sv, cache := s.env.SavesDir, s.env.CacheDir
	out := []ctxMove{
		{filepath.Join(sv, from), filepath.Join(sv, to), true},
		{filepath.Join(cache, "wine", from), filepath.Join(cache, "wine", to), true},
		{s.copyUsersStash(from), s.copyUsersStash(to), true},
		{filepath.Join(sv, ".images", from), filepath.Join(sv, ".images", to), false},
		{filepath.Join(sv, ".work", from), filepath.Join(sv, ".work", to), false},
	}
	root := s.StateRoot()
	peers, _ := os.ReadDir(root)
	for _, p := range peers {
		if src := syncStatePath(root, p.Name(), from); p.IsDir() && isFile(src) {
			out = append(out, ctxMove{src, syncStatePath(root, p.Name(), to), false})
		}
	}
	if dir := s.backupDir(); dir != "" {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if m := backupNameRe.FindStringSubmatch(e.Name()); m != nil && m[1] == from && e.Type().IsRegular() {
				out = append(out, ctxMove{filepath.Join(dir, e.Name()), filepath.Join(dir, to+e.Name()[len(from):]), false})
			}
		}
	}
	return out
}

// oldNames : noms à l'ancienne (dossiers, .images, .work, copies de travail, mises de côté, états,
// copies de secours) dont le nom technique est key, triés, key exclue, ainsi que tout nom qui est le
// contexte d'un autre jeu (otherGame : sa propre identité, ou un autre système).
func (s *Syncer) oldNames(key, system string) []string {
	sv := s.env.SavesDir
	names := visibleDirs(sv)
	names = append(names, visibleDirs(filepath.Join(s.env.CacheDir, "wine"))...)
	names = append(names, visibleDirs(filepath.Dir(s.copyUsersStash("x")))...)
	for _, d := range []string{filepath.Join(sv, ".images"), filepath.Join(sv, ".work")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	peers, _ := os.ReadDir(s.StateRoot())
	for _, p := range peers {
		entries, _ := os.ReadDir(filepath.Join(s.StateRoot(), p.Name()))
		for _, e := range entries {
			if n, ok := strings.CutSuffix(e.Name(), ".json"); ok {
				names = append(names, n)
			}
		}
	}
	if dir := s.backupDir(); dir != "" {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if m := backupNameRe.FindStringSubmatch(e.Name()); m != nil {
				names = append(names, m[1])
			}
		}
	}
	var out []string
	for _, n := range names {
		if n == key || !ValidGame(n) || strings.HasPrefix(n, syncDirPrefix) || strings.HasPrefix(n, syncSwitchPrefix) ||
			(TechName(n, system) != key && TechName(n, "") != key) || slices.Contains(out, n) || s.otherGame(n, system) {
			continue
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// otherGame : le nom n est le contexte d'un autre jeu, jamais un ancien nom de celui de système
// system : il a déjà sa propre identité, ou son système connu (image mémorisée .images/<n>, sinon
// l'image de ce nom exact dans les roms/) n'est pas system. La version PC et la version arcade d'un
// même jeu ont le même nom technique sans préfixe : sans ce contrôle, l'une prendrait l'autre.
func (s *Syncer) otherGame(n, system string) bool {
	if _, ok := s.LoadIdentity(n); ok {
		return true
	}
	other, known := "", false
	if data, err := os.ReadFile(filepath.Join(s.env.SavesDir, ".images", n)); err == nil {
		if p := strings.TrimRight(string(data), "\n"); filepath.IsAbs(p) {
			other, known = SystemOf(p), true
		}
	}
	if !known && s.env.ImageSystem != nil {
		other, known = s.env.ImageSystem(n)
	}
	return known && plainSystem(other) != plainSystem(system)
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

// plainSystem : préfixe que le système donne à la clé (TechName) : "" pour win ou aucun.
func plainSystem(system string) string {
	if system == "" || system == "win" {
		return ""
	}
	return techCore(system)
}

// newestOf : date de la sauvegarde la plus récente du contexte name ; faux sans sauvegarde.
func (s *Syncer) newestOf(name string) (int64, bool) {
	files := CollectSaveFiles(s.UsersDir(name))
	return NewestSave(files), len(files) > 0
}

// migrateTo : renomme vers key les contextes à l'ancien nom. Un contexte déjà en place sous key
// (couche, copie de travail ou mise de côté : hasData ; ou des sauvegardes) n'est jamais renommé :
// un ancien nom qui a encore des sauvegardes reste en place, signalé, quelle que soit sa date ; un
// ancien nom sans sauvegarde n'y apporte que .images, .work, états et copies de secours, ses
// éléments porteurs de sauvegardes restent en place, signalés. Première migration (rien sous key)
// avec plusieurs anciens noms qui ont des sauvegardes : celui dont la sauvegarde est la plus récente
// va sous key, les autres restent en place, signalés. Chaque étape est idempotente : une migration
// interrompue s'achève au prochain appel.
func (s *Syncer) migrateTo(key, system string) []string {
	cands := s.oldNames(key, system)
	if len(cands) == 0 {
		return nil
	}
	_, keyHas := s.newestOf(key)
	keyInUse := keyHas || s.hasData(key)
	winner := ""
	var best int64
	var withSaves []string
	for _, c := range cands {
		if t, ok := s.newestOf(c); ok {
			withSaves = append(withSaves, c)
			if !keyInUse && (winner == "" || t > best) {
				winner, best = c, t
			}
		}
	}
	var notes []string
	// Le gagnant d'abord : un ancien nom sans sauvegarde ne lui prend pas la place.
	if winner != "" {
		notes = append(notes, s.moveContext(winner, key, false)...)
	}
	for _, c := range cands {
		switch {
		case c == winner:
		case slices.Contains(withSaves, c) && keyInUse:
			notes = append(notes, fmt.Sprintf("doublon laissé : saves/%s (%s déjà en place)", c, key))
		case slices.Contains(withSaves, c):
			notes = append(notes, fmt.Sprintf("doublon laissé : saves/%s (plus ancien que %s)", c, key))
		default:
			// Un élément porteur de sauvegardes ne rejoint pas un contexte qui en a déjà un : il
			// pourrait masquer le sien (UsersDir préfère la couche).
			notes = append(notes, s.moveContext(c, key, s.hasData(key))...)
		}
	}
	return notes
}

// hasData : le contexte name a un élément porteur de sauvegardes (couche saves/<nom>, copie de
// travail ou mise de côté non vides ; la couche compte dès qu'elle existe).
func (s *Syncer) hasData(name string) bool {
	if isDirPath(filepath.Join(s.env.SavesDir, name)) {
		return true
	}
	for _, m := range s.contextMoves(name, name) {
		if m.data && exists(m.src) && !isEmptyDir(m.src) {
			return true
		}
	}
	return false
}

// moveContext : renomme les éléments du contexte from vers to. Source absente : rien ; cible déjà
// là : la source reste (dossier vide : retiré) et c'est signalé. keepData : les éléments porteurs de
// sauvegardes restent en place, signalés. Rien n'est écrasé ni effacé.
func (s *Syncer) moveContext(from, to string, keepData bool) []string {
	var notes []string
	moved := false
	for _, m := range s.contextMoves(from, to) {
		if !exists(m.src) {
			continue
		}
		if keepData && m.data {
			notes = append(notes, fmt.Sprintf("laissé : %s (%s déjà en place)", s.shown(m.src), to))
			continue
		}
		if exists(m.dst) {
			if isEmptyDir(m.src) && os.Remove(m.src) == nil {
				continue
			}
			notes = append(notes, fmt.Sprintf("laissé : %s (%s existe déjà)", s.shown(m.src), to))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(m.dst), 0o755); err != nil {
			notes = append(notes, fmt.Sprintf("échec : %s → %s : %v", s.shown(m.src), to, err))
			continue
		}
		if err := os.Rename(m.src, m.dst); err != nil {
			notes = append(notes, fmt.Sprintf("échec : %s → %s : %v", s.shown(m.src), to, err))
			continue
		}
		moved = true
	}
	if moved {
		notes = append([]string{from + " → " + to}, notes...)
	}
	return notes
}

// shown : chemin pour le journal, relatif aux sauvegardes (saves/...) ou au cache (cache/...).
func (s *Syncer) shown(p string) string {
	for _, r := range [][2]string{{s.env.SavesDir, "saves"}, {s.env.CacheDir, "cache"}} {
		if rel, err := filepath.Rel(r[0], p); err == nil && !strings.HasPrefix(rel, "..") {
			return r[1] + "/" + filepath.ToSlash(rel)
		}
	}
	return p
}

// exists : chemin présent (lien compris, jamais suivi).
func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// isEmptyDir : dossier (pas un lien) sans aucune entrée.
func isEmptyDir(p string) bool {
	st, err := os.Lstat(p)
	if err != nil || !st.IsDir() {
		return false
	}
	entries, err := os.ReadDir(p)
	return err == nil && len(entries) == 0
}
