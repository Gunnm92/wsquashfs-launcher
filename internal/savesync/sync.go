package savesync

// Synchronisation manuelle des sauvegardes de partie entre machines (--sync) :
// le cœur local, sans réseau. Le périmètre est celui de --save (copyGameSaves) :
// sous users/, les profils hors comptes système, seulement les sous-dossiers
// saveProfileDirs, sans les caches. Les fonctions prennent des chemins explicites
// pour être testées en simulant deux machines dans un même test.

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"wsquashfs-launcher/internal/ui"
)

// syncProfileToken : nom neutre du profil dans les archives quand la source n'a qu'un profil
// (le profil Wine change d'une machine à l'autre : steamuser, deck, arcade...).
const syncProfileToken = "_profil_"

// syncDefaultProfile : profil Wine supposé quand la machine n'en a aucun et que l'envoi n'en précise pas.
const syncDefaultProfile = "steamuser"

// IsSystemProfile : comptes Windows système, jamais synchronisés.
func IsSystemProfile(name string) bool {
	switch name {
	case "Public", "All Users", "Default User", "LocalService", "NetworkService":
		return true
	}
	return false
}

// SharedProfile : profil Windows commun (C:\Users\Public). Compte système, mais des jeux y écrivent
// leurs sauvegardes (émulateurs Steam : Public/Documents/Steam/<émulateur>/<appid>). Il est dans le
// périmètre sous son propre nom : jamais remplacé par syncProfileToken, jamais compté comme profil
// d'utilisateur (profil unique, profil qui reçoit le token).
const SharedProfile = "Public"

// userProfiles : profils (dossiers) de users/ hors comptes système, triés.
// Un lien vers un dossier n'est pas un profil.
func userProfiles(users string) []string {
	entries, err := os.ReadDir(users)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !IsSystemProfile(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// File : une sauvegarde du périmètre. Rel est relatif à users/, avec "/" et le profil réel en tête.
// MTime en secondes Unix.
type File struct {
	Rel   string
	Size  int64
	MTime int64
}

// splitRel : profil et chemin restant d'un Rel ("deck", "Documents/x.sav").
func splitRel(rel string) (profile, rest string) {
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		return rel[:i], rel[i+1:]
	}
	return rel, ""
}

// CollectSaveFiles : fichiers du périmètre de sauvegarde, triés par Rel. Dossier absent : nil.
// Les liens ne sont jamais suivis (Lstat, Walk ne descend pas dans les liens).
func CollectSaveFiles(users string) []File {
	var out []File
	profiles := userProfiles(users)
	if st, err := os.Lstat(filepath.Join(users, SharedProfile)); err == nil && st.IsDir() {
		profiles = append(profiles, SharedProfile)
	}
	for _, p := range profiles {
		for _, sub := range saveProfileDirs {
			src := filepath.Join(users, p, filepath.FromSlash(sub))
			if st, err := os.Lstat(src); err != nil || !st.IsDir() {
				continue
			}
			_ = filepath.Walk(src, func(f string, info os.FileInfo, err error) error {
				if err != nil {
					return nil
				}
				if info.IsDir() && isCacheDirName(info.Name()) {
					return filepath.SkipDir
				}
				if !info.Mode().IsRegular() || strings.HasPrefix(info.Name(), ".wh.") {
					return nil
				}
				rel, err := filepath.Rel(users, f)
				if err != nil {
					return nil
				}
				out = append(out, File{
					Rel:   filepath.ToSlash(rel),
					Size:  info.Size(),
					MTime: info.ModTime().Unix(),
				})
				return nil
			})
		}
	}
	slices.SortFunc(out, func(a, b File) int { return cmp.Compare(a.Rel, b.Rel) })
	return out
}

// fileProfiles : profils réels d'utilisateur ayant au moins un fichier dans files, triés. Un profil
// vide n'y figure pas, SharedProfile non plus (il garde son nom partout).
func fileProfiles(files []File) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		p, _ := splitRel(f.Rel)
		if p != SharedProfile && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// saveFingerprint : empreinte du périmètre (sha256 hex) ; "" sans fichier. Quand les fichiers ne
// viennent que d'un profil, celui-ci est remplacé par syncProfileToken : deux machines aux mêmes
// fichiers ont la même empreinte, même si l'une a un profil vide en plus.
func saveFingerprint(users string, files []File) string {
	if len(files) == 0 {
		return ""
	}
	single := len(fileProfiles(files)) == 1
	lines := make([]string, 0, len(files))
	for _, f := range files {
		rel := f.Rel
		if single {
			rel = tokenRel(rel)
		}
		lines = append(lines, fmt.Sprintf("%s\x00%d\x00%d\n", rel, f.Size, f.MTime))
	}
	return hashLines(lines)
}

// contentKey : clé du cache des hash de fichiers (chemin absolu, taille, date).
type contentKey struct {
	path  string
	size  int64
	mtime int64
}

// contentCacheMax : nombre d'entrées au-delà duquel le cache des hash est vidé.
const contentCacheMax = 20000

var (
	contentCacheMu sync.Mutex
	contentCache   = map[contentKey]string{}
)

// fileContentHash : sha256 hex du contenu d'un fichier, mis en cache tant que sa taille et sa date
// ne changent pas (pas de relecture à chaque listing). ok est faux si le fichier est illisible.
func fileContentHash(path string, size, mtime int64) (string, bool) {
	key := contentKey{path, size, mtime}
	contentCacheMu.Lock()
	sum, hit := contentCache[key]
	contentCacheMu.Unlock()
	if hit {
		return sum, true
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false
	}
	sum = hex.EncodeToString(h.Sum(nil))
	contentCacheMu.Lock()
	if len(contentCache) >= contentCacheMax {
		contentCache = map[contentKey]string{}
	}
	contentCache[key] = sum
	contentCacheMu.Unlock()
	return sum, true
}

// contentFingerprint : empreinte du contenu (sha256 hex des lignes triées « chemin \x00 sha256 du
// fichier \n »), sans tenir compte des dates. root : dossier des fichiers ; game : cible de jeu, dont
// le profil unique est remplacé par syncProfileToken comme dans saveFingerprint. "" sans fichier,
// ou si un fichier est illisible (on retombe alors sur l'empreinte habituelle).
func contentFingerprint(root string, files []File, game bool) string {
	return contentFingerprintOf(root, files, game && len(fileProfiles(files)) == 1)
}

// contentFingerprintOf : contentFingerprint, le profil unique remplacé par syncProfileToken si single.
func contentFingerprintOf(root string, files []File, single bool) string {
	if len(files) == 0 {
		return ""
	}
	lines := make([]string, 0, len(files))
	for _, f := range files {
		sum, ok := fileContentHash(filepath.Join(root, filepath.FromSlash(f.Rel)), f.Size, f.MTime)
		if !ok {
			return ""
		}
		rel := f.Rel
		if single {
			rel = tokenRel(rel)
		}
		lines = append(lines, rel+"\x00"+sum+"\n")
	}
	return hashLines(lines)
}

// hashLines : sha256 hexadécimal des lignes, triées.
func hashLines(lines []string) string {
	slices.Sort(lines)
	h := sha256.New()
	for _, l := range lines {
		_, _ = io.WriteString(h, l)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// NewestSave : plus grand MTime du périmètre, 0 si vide.
func NewestSave(files []File) int64 {
	var newest int64
	for _, f := range files {
		if f.MTime > newest {
			newest = f.MTime
		}
	}
	return newest
}

// SaveSize : taille totale des sauvegardes du périmètre, en octets.
func SaveSize(files []File) int64 {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return total
}

// tokenRel : rel avec son profil remplacé par syncProfileToken (sauf SharedProfile, qui garde son nom).
func tokenRel(rel string) string {
	profile, rest := splitRel(rel)
	if profile == SharedProfile {
		return rel
	}
	return syncProfileToken + "/" + rest
}

// archiveEntryName : nom d'une entrée d'archive ; le profil devient le token s'il est seul
// (SharedProfile garde son nom).
func archiveEntryName(rel string, single bool) string {
	profile, rest := splitRel(rel)
	if !single || profile == SharedProfile {
		return rel
	}
	if rest == "" {
		return syncProfileToken
	}
	return syncProfileToken + "/" + rest
}

// writeSaveArchive : tar.gz des fichiers (entrées "<profil ou token>/<chemin>", dossiers
// intermédiaires compris, avec mode et date). Retourne le nom réel du profil quand il est seul
// (le token a été utilisé), "" sinon.
func writeSaveArchive(w io.Writer, users string, files []File) (profile string, err error) {
	profs := fileProfiles(files)
	single := len(profs) == 1
	if single {
		profile = profs[0]
	}
	if err := writeArchiveTree(w, users, files, func(rel string) string { return archiveEntryName(rel, single) }); err != nil {
		return "", err
	}
	return profile, nil
}

// writeArchiveTree : tar.gz des fichiers de root (Rel relatifs à root), dossiers intermédiaires
// compris, avec mode et date ; name donne le nom d'entrée d'un chemin relatif.
func writeArchiveTree(w io.Writer, root string, files []File, name func(rel string) string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	dirsDone := map[string]bool{}
	for _, f := range files {
		// Dossiers intermédiaires, une fois chacun, avant leurs fichiers.
		parts := strings.Split(f.Rel, "/")
		for i := 1; i < len(parts); i++ {
			dirRel := strings.Join(parts[:i], "/")
			if dirsDone[dirRel] {
				continue
			}
			dirsDone[dirRel] = true
			st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dirRel)))
			if err != nil {
				return err
			}
			hdr := &tar.Header{
				Typeflag: tar.TypeDir,
				Name:     name(dirRel) + "/",
				Mode:     int64(st.Mode().Perm()),
				ModTime:  time.Unix(st.ModTime().Unix(), 0),
			}
			if err := tw.WriteHeader(hdr); err != nil {
				return fmt.Errorf("en-tête tar de %s : %w", dirRel, err)
			}
		}
		fp := filepath.Join(root, filepath.FromSlash(f.Rel))
		st, err := os.Lstat(fp)
		if err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("%s : fichier absent ou non régulier", f.Rel)
		}
		src, err := os.Open(fp)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     name(f.Rel),
			Mode:     int64(st.Mode().Perm()),
			Size:     st.Size(),
			ModTime:  time.Unix(st.ModTime().Unix(), 0),
		}
		err = tw.WriteHeader(hdr)
		if err == nil {
			_, err = io.CopyN(tw, src, st.Size())
		}
		_ = src.Close()
		if err != nil {
			return fmt.Errorf("écriture de %s : %w", f.Rel, err)
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("fermeture de l'archive : %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("fermeture de l'archive : %w", err)
	}
	return nil
}

// syncEntry : entrée d'archive acceptée : profil (token non résolu), chemin restant, dossier ou fichier.
type syncEntry struct {
	profile string
	rest    string
	isDir   bool
}

// checkSyncEntry : refuse ce que l'archive ne peut pas contenir (chemins absolus ou "..", liens,
// types spéciaux, profil système sauf SharedProfile, hors d'un sous-dossier saveProfileDirs, caches, .wh.).
func checkSyncEntry(hdr *tar.Header) (syncEntry, error) {
	refuse := func(why string) (syncEntry, error) {
		return syncEntry{}, fmt.Errorf("entrée refusée (%s) : %q", why, hdr.Name)
	}
	var e syncEntry
	switch hdr.Typeflag {
	case tar.TypeReg:
	case tar.TypeDir:
		e.isDir = true
	default:
		return refuse("type non autorisé")
	}
	name := hdr.Name
	if e.isDir {
		name = strings.TrimSuffix(name, "/")
	}
	if strings.HasPrefix(name, "/") {
		return refuse("chemin absolu")
	}
	parts := strings.Split(name, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return refuse("chemin invalide")
		}
	}
	e.profile = parts[0]
	if e.profile != syncProfileToken && e.profile != SharedProfile && IsSystemProfile(e.profile) {
		return refuse("profil système")
	}
	if len(parts) == 1 {
		if !e.isDir {
			return refuse("fichier hors d'un profil")
		}
		return e, nil
	}
	sub := parts[1:]
	e.rest = strings.Join(sub, "/")
	// Chaque composant du chemin : un dossier intermédiaire doit mener à un saveProfileDirs,
	// un fichier doit être dedans.
	inside, toward := false, false
	for _, sd := range saveProfileDirs {
		if strings.HasPrefix(e.rest, sd+"/") || (e.isDir && e.rest == sd) {
			inside = true
		}
		if e.isDir && strings.HasPrefix(sd, e.rest+"/") {
			toward = true
		}
	}
	if !inside && !(e.isDir && toward) {
		return refuse("hors des sous-dossiers de sauvegarde")
	}
	dirParts := sub
	if !e.isDir {
		dirParts = sub[:len(sub)-1]
		if strings.HasPrefix(sub[len(sub)-1], ".wh.") {
			return refuse("fichier .wh.")
		}
	}
	for _, c := range dirParts {
		if isCacheDirName(c) {
			return refuse("dossier de cache")
		}
	}
	return e, nil
}

// validSyncProfileName : nom de profil local acceptable (pas système, pas de séparateur).
func validSyncProfileName(name string) bool {
	return name != "" && name != "." && name != ".." && name != syncProfileToken &&
		!strings.ContainsAny(name, "/\x00") && !IsSystemProfile(name)
}

// localSyncProfile : profil local qui reçoit le token. Préférence : le profil unique portant des
// sauvegardes, sinon le profil unique de users/ (même vide), sinon l'envoyeur (origProfile), sinon
// syncDefaultProfile.
func localSyncProfile(users, origProfile string) (string, error) {
	if withSaves := fileProfiles(CollectSaveFiles(users)); len(withSaves) == 1 {
		return withSaves[0], nil
	}
	if profs := userProfiles(users); len(profs) == 1 {
		return profs[0], nil
	}
	if origProfile == "" {
		return syncDefaultProfile, nil
	}
	if !validSyncProfileName(origProfile) {
		return "", fmt.Errorf("profil d'origine refusé : %q", origProfile)
	}
	return origProfile, nil
}

// syncMove : fichier extrait à déplacer à sa place dans users/.
type syncMove struct {
	src, dst string
	mtime    int64
}

// checkSyncDests : users/ et chaque composant existant entre users/ et une destination doivent être
// de vrais dossiers, jamais des liens (un dossier à la place du fichier final : voir swapFiles). Lecture seule.
func checkSyncDests(users string, moves []syncMove) error {
	if st, err := os.Lstat(users); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s est un lien, synchro refusée pour ce jeu", users)
	}
	for _, m := range moves {
		rel, err := filepath.Rel(users, m.dst)
		if err != nil {
			return fmt.Errorf("chemin de %s : %w", m.dst, err)
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		cur := users
		for i, p := range parts {
			cur = filepath.Join(cur, p)
			st, err := os.Lstat(cur)
			if os.IsNotExist(err) {
				break
			}
			if err != nil {
				return err
			}
			if st.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s est un lien, synchro refusée pour ce jeu", cur)
			}
			if i < len(parts)-1 && !st.IsDir() {
				return fmt.Errorf("%s n'est pas un dossier, synchro refusée pour ce jeu", cur)
			}
		}
	}
	return nil
}

// syncMaxUnpacked : taille décompressée maximale d'une archive reçue (somme des fichiers). Au-delà,
// l'extraction s'arrête et rien n'est modifié. Variable pour les tests.
var syncMaxUnpacked int64 = 4 << 30

// TempMaxAge : âge au-delà duquel une archive temporaire de synchro est un reste (processus tué) :
// --clean la retire.
const TempMaxAge = 24 * time.Hour

// TempDir : dossier des archives temporaires de synchro, dans le cache du lanceur (sur disque).
func (s *Syncer) TempDir() string {
	return filepath.Join(s.env.CacheDir, "tmp")
}

// TempFile : fichier temporaire d'une archive de synchro (envoyée par l'agent, reçue par --sync).
// Dans le cache du lanceur et non dans /tmp, souvent en mémoire : une grosse sauvegarde y prendrait
// la RAM. Cache inconnu ou non inscriptible : dossier temporaire du système.
func (s *Syncer) TempFile(pattern string) (*os.File, error) {
	if s.env.CacheDir != "" {
		if err := os.MkdirAll(s.TempDir(), 0o700); err == nil {
			if f, err := os.CreateTemp(s.TempDir(), pattern); err == nil {
				return f, nil
			}
		}
	}
	return os.CreateTemp("", pattern)
}

// PruneTemp : retire les archives temporaires de synchro laissées par un processus tué (plus
// vieilles que TempMaxAge : une synchro en cours n'est pas touchée). Retourne la place libérée.
func (s *Syncer) PruneTemp() (freed int64) {
	entries, _ := os.ReadDir(s.TempDir())
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) < TempMaxAge {
			continue
		}
		if os.Remove(filepath.Join(s.TempDir(), e.Name())) == nil {
			freed += info.Size()
		}
	}
	return freed
}

// archiveFileMode : droits d'un fichier extrait d'une archive de synchro : ceux de l'en-tête (bits
// de permission seulement), lisible et inscriptible par son propriétaire au moins ; 644 si l'en-tête
// n'en donne pas.
func archiveFileMode(hdr *tar.Header) os.FileMode {
	mode := os.FileMode(hdr.Mode).Perm()
	if mode == 0 {
		return 0o644
	}
	return mode | 0o600
}

// applySaveArchive : remplace le périmètre de users/ par le contenu de l'archive. Tout est extrait
// d'abord dans un dossier temporaire frère : une archive refusée ne modifie rien. Seuls les fichiers du
// périmètre actuel sont retirés ; le reste de users/ n'est jamais touché. Le jeu doit être arrêté.
// Refusées avant toute modification : une archive sans fichier (« archive vide »), une archive qui
// dépasse syncMaxUnpacked décompressés.
func applySaveArchive(r io.Reader, users string, origProfile string) error {
	local, err := localSyncProfile(users, origProfile)
	if err != nil {
		return err
	}
	entry := func(hdr *tar.Header) (string, bool, error) {
		e, err := checkSyncEntry(hdr)
		if err != nil {
			return "", false, err
		}
		profile := e.profile
		if profile == syncProfileToken {
			profile = local
		}
		rel := profile
		if e.rest != "" {
			rel += "/" + e.rest
		}
		return rel, e.isDir, nil
	}
	return replaceFromArchive(r, users, entry, func() []File { return CollectSaveFiles(users) })
}

// replaceFromArchive : extrait l'archive dans un dossier temporaire frère de root (entry valide chaque
// entrée et donne son chemin relatif à root), puis remplace les fichiers current() de root par ceux de
// l'archive. Rien n'est modifié tant que toute l'archive n'est pas extraite et vérifiée ; ensuite, un
// échec remet les anciens fichiers en place (swapFiles).
func replaceFromArchive(r io.Reader, root string, entry func(*tar.Header) (string, bool, error), current func() []File) error {
	parent := filepath.Dir(root)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".wsq-sync-")
	if err != nil {
		return err
	}
	keep := false // dossier temporaire gardé : il porte les seuls exemplaires des anciens fichiers
	defer func() {
		if !keep {
			_ = os.RemoveAll(tmp)
		}
	}()
	fresh, aside := filepath.Join(tmp, "new"), filepath.Join(tmp, "old")

	zr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("décompression de l'archive : %w", err)
	}
	defer func() { _ = zr.Close() }()

	var moves []syncMove
	var unpacked int64
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("lecture de l'archive : %w", err)
		}
		rel, isDir, err := entry(hdr)
		if err != nil {
			return err
		}
		// Taille annoncée par l'en-tête : une archive truquée ne fait pas écrire plus que la limite.
		if !isDir {
			unpacked += hdr.Size
			if unpacked > syncMaxUnpacked {
				return fmt.Errorf("archive trop volumineuse : plus de %s décompressés", ui.SizeText(syncMaxUnpacked))
			}
		}
		p := filepath.Join(fresh, filepath.FromSlash(rel))
		if isDir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		mode := archiveFileMode(hdr)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, cerr := io.CopyN(f, tr, hdr.Size)
		if err := f.Close(); cerr == nil {
			cerr = err
		}
		// Droits de l'archive tels quels (la création les a filtrés par l'umask).
		if cerr == nil {
			cerr = os.Chmod(p, mode)
		}
		if cerr != nil {
			return cerr
		}
		moves = append(moves, syncMove{
			src:   p,
			dst:   filepath.Join(root, filepath.FromSlash(rel)),
			mtime: hdr.ModTime.Unix(),
		})
	}

	// Une archive sans fichier effacerait le périmètre local : refusée.
	if len(moves) == 0 {
		return errors.New("archive vide")
	}
	// Tout a été extrait sans erreur, et rien n'est encore modifié : les destinations ne doivent pas
	// passer par un lien (MkdirAll et Rename suivraient le lien et écriraient hors de root).
	if err := checkSyncDests(root, moves); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	restored, err := swapFiles(root, aside, current(), moves)
	if err == nil {
		return nil
	}
	if !restored {
		keep = true
		return fmt.Errorf("%w ; anciens fichiers non remis en place, gardés dans %s", err, tmp)
	}
	return fmt.Errorf("%w ; anciens fichiers remis en place", err)
}

// syncRename : os.Rename. Variable pour les tests (disque en panne).
var syncRename = os.Rename

// swapFiles : met les fichiers old de root de côté dans aside (même disque : renommages, rien n'est
// effacé), puis pose ceux de moves. En cas d'échec, remet tout comme avant ; restored est faux si ce
// retour n'a pas pu se faire en entier : aside garde alors ce qui manque à root.
func swapFiles(root, aside string, old []File, moves []syncMove) (restored bool, err error) {
	var saved []string // Rel des fichiers mis de côté
	var placed []string
	var emptied []string // dossiers vides retirés pour laisser la place à un fichier
	undo := func() bool {
		ok := true
		for _, p := range placed {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				ok = false
			}
		}
		for _, d := range emptied {
			if os.MkdirAll(d, 0o755) != nil {
				ok = false
			}
		}
		for _, rel := range saved {
			dst := filepath.Join(root, filepath.FromSlash(rel))
			if os.MkdirAll(filepath.Dir(dst), 0o755) != nil ||
				syncRename(filepath.Join(aside, filepath.FromSlash(rel)), dst) != nil {
				ok = false
			}
		}
		return ok
	}
	for _, f := range old {
		to := filepath.Join(aside, filepath.FromSlash(f.Rel))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return undo(), err
		}
		err := syncRename(filepath.Join(root, filepath.FromSlash(f.Rel)), to)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return undo(), err
		}
		saved = append(saved, f.Rel)
	}
	for _, m := range moves {
		if err := os.MkdirAll(filepath.Dir(m.dst), 0o755); err != nil {
			return undo(), err
		}
		if st, err := os.Lstat(m.dst); err == nil && st.IsDir() {
			dirs, err := removeEmptyTree(m.dst)
			emptied = append(emptied, dirs...)
			if err != nil {
				return undo(), err
			}
		}
		if err := syncRename(m.src, m.dst); err != nil {
			return undo(), err
		}
		placed = append(placed, m.dst)
		t := time.Unix(m.mtime, 0)
		if err := os.Chtimes(m.dst, t, t); err != nil {
			return undo(), err
		}
	}
	return true, nil
}

// removeEmptyTree : retire un dossier qui ne contient que des dossiers vides ; erreur s'il contient
// autre chose (os.Remove ne retire jamais un dossier non vide). Retourne les dossiers retirés.
func removeEmptyTree(dir string) (removed []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			return removed, fmt.Errorf("%s est un dossier non vide, un fichier est attendu", dir)
		}
		sub, err := removeEmptyTree(filepath.Join(dir, e.Name()))
		removed = append(removed, sub...)
		if err != nil {
			return removed, err
		}
	}
	if err := os.Remove(dir); err != nil {
		return removed, err
	}
	return append(removed, dir), nil
}

// State : état de la dernière synchro avec une machine distante, pour un jeu.
type State struct {
	Fingerprint string    `json:"fingerprint"`
	At          time.Time `json:"at"`
}

var syncIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidID : identifiant de machine, sûr dans un nom de fichier.
func ValidID(id string) bool {
	return syncIDRe.MatchString(id)
}

// ValidGame : nom de jeu sûr (règle commune avec le manager, contract/cases/names.yaml) : non vide,
// 200 caractères au plus, ni « / », ni « \ », ni caractère de contrôle, pas de « . » initial, pas de
// « .. », et pas de suffixe .wsquashfs ni .pc (casse ignorée) : un nom de fichier d'image ou de
// dossier Windows n'est pas un nom de jeu.
func ValidGame(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxGameRunes || strings.HasPrefix(name, ".") ||
		strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	for _, r := range name {
		if r < 0x20 {
			return false
		}
	}
	lower := strings.ToLower(name)
	return !strings.HasSuffix(lower, ".wsquashfs") && !strings.HasSuffix(lower, ".pc")
}

// maxGameRunes : longueur maximale d'un nom de jeu (en caractères), comme le manager.
const maxGameRunes = 200

// syncStatePath : <stateRoot>/<peerID>/<jeu>.json
func syncStatePath(stateRoot, peerID, game string) string {
	return filepath.Join(stateRoot, peerID, game+".json")
}

// LoadState : état enregistré ; absent, illisible ou identifiant invalide : état zéro.
func LoadState(stateRoot, peerID, game string) State {
	if !ValidID(peerID) || !ValidGame(game) {
		return State{}
	}
	data, err := os.ReadFile(syncStatePath(stateRoot, peerID, game))
	if err != nil {
		return State{}
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}
	}
	return st
}

// SaveState : enregistre l'empreinte après une synchro, par écriture atomique.
func SaveState(stateRoot, peerID, game, fp string) error {
	if !ValidID(peerID) || !ValidGame(game) {
		return fmt.Errorf("état de synchro refusé : %q / %q", peerID, game)
	}
	path := syncStatePath(stateRoot, peerID, game)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(State{Fingerprint: fp, At: time.Now().UTC()}, "", "  ")
	if err != nil {
		return fmt.Errorf("encodage de l'état de synchro : %w", err)
	}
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

// RemoveState : efface l'état de synchro de cette machine pour ce jeu ; absent : rien à faire.
// Les états des autres machines ne sont pas touchés.
func RemoveState(stateRoot, peerID, game string) error {
	if !ValidID(peerID) || !ValidGame(game) {
		return fmt.Errorf("état de synchro refusé : %q / %q", peerID, game)
	}
	if err := os.Remove(syncStatePath(stateRoot, peerID, game)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// syncAction : ce que la synchro doit faire pour un jeu.
type syncAction int

const (
	syncUpToDate syncAction = iota
	syncSend
	syncReceive
	syncConflict // les deux ont changé : rien n'est écrasé, l'utilisateur départage dans le manager
)

// syncSide : un côté d'une synchro. FP : empreinte ("" sans sauvegarde) ; State : empreinte de la
// dernière synchro vue de ce côté ("" inconnue) ; Size : taille de la partie (GameMeasure, sans
// journaux ni caches), -1 si inconnue ; Newest et Content : ceux de la partie quand les deux tailles
// sont connues, sinon ceux de tout le périmètre ("" : contenu inconnu).
type syncSide struct {
	FP, State, Content string
	Newest, Size       int64
}

// decideSync : sens de la synchro (règle d'Unison, comme decide du manager ; mêmes cas :
// contract/cases/sync-decisions.yaml) :
//   - même empreinte, mêmes contenus non vides, ou aucune partie des deux côtés : à jour ;
//   - un côté n'a rien : l'autre est copié (une copie sans partie face à rien : à jour) ;
//   - un seul côté a changé depuis son état : il gagne, sauf une copie sans partie face à une copie
//     qui en a (conflit) ; les deux ont changé : conflit ;
//   - état inconnu des deux côtés (première synchro) : règle de la taille (ahead), taille inconnue
//     d'un côté : conflit, jamais la date seule.
func decideSync(local, remote syncSide) syncAction {
	switch {
	case local.FP == remote.FP:
		return syncUpToDate
	case local.Content != "" && local.Content == remote.Content:
		return syncUpToDate
	case local.FP == "":
		return syncReceive
	case remote.FP == "":
		if local.Size == 0 {
			return syncUpToDate // rien à envoyer : pas de partie
		}
		return syncSend
	case local.Size == 0 && remote.Size == 0:
		return syncUpToDate
	case local.State == "" && remote.State == "":
		if local.Size < 0 || remote.Size < 0 {
			return syncConflict
		}
		switch ahead(local.Size, local.Newest, remote.Size, remote.Newest) {
		case 1:
			return syncSend
		case -1:
			return syncReceive
		}
		return syncConflict
	}
	lc := local.FP != local.State
	rc := remote.FP != remote.State
	if lc == rc {
		return syncConflict
	}
	// Un seul côté a changé : il gagne, sauf si sa partie est nettement plus légère que l'autre
	// (règle de la taille) : la plus lourde n'est jamais remplacée par la plus légère.
	if local.Size >= 0 && remote.Size >= 0 {
		order := ahead(local.Size, 0, remote.Size, 0) // la taille seule, pas la date
		if (lc && order < 0) || (rc && order > 0) {
			return syncConflict
		}
	}
	if lc {
		return syncSend
	}
	return syncReceive
}

// sides : les deux côtés d'une synchro pour decideSync, d'après les fichiers d'ici et la liste
// distante (game_size de l'agent 21 ; absent : taille inconnue).
func sides(t Target, files []File, fp, state string, remote RemoteSave) (syncSide, syncSide) {
	game := t.Game(files)
	local := syncSide{FP: fp, State: state, Newest: NewestSave(files), Content: t.Content(files), Size: game.Size}
	other := syncSide{FP: remote.Fingerprint, State: remote.State, Newest: remote.Newest, Content: remote.Content, Size: -1}
	if remote.GameSize != nil {
		other.Size = *remote.GameSize
		local.Newest, local.Content = game.Newest, game.Content
		other.Newest, other.Content = remote.GameNewest, remote.GameContent
	}
	return local, other
}

// String : libellé court affiché à l'utilisateur.
func (a syncAction) String() string {
	switch a {
	case syncUpToDate:
		return "à jour"
	case syncSend:
		return "envoi"
	case syncReceive:
		return "réception"
	case syncConflict:
		return "conflit : à départager"
	}
	return "?"
}

// UsersDir : users/ effectif d'un jeu sur cette machine. En overlay, ce sont celles du prefix du
// jeu (savesDir/<jeu>/pfx) quand elles existent. En mode copy, la copie de travail
// (cacheDir/wine/<jeu>) si elle est marquée .wsquashfs_cache, sinon la mise de côté de
// restoreCopyUsers. Le mode en vigueur n'est pas enregistré : l'overlay l'emporte quand il a des
// sauvegardes, car il n'existe que lorsque le mode copy est le repli d'un overlay en échec.
// Le jeu doit être arrêté (la couche et la copie sont alors à jour).
func (s *Syncer) UsersDir(name string) string {
	overlay := filepath.Join(s.env.SavesDir, name, "pfx", "drive_c", "users")
	if isDirPath(overlay) {
		return overlay
	}
	copyDir := filepath.Join(s.env.CacheDir, "wine", name)
	if isFile(copyDir + "/.wsquashfs_cache") {
		return copyDir + "/drive_c/users"
	}
	if stash := s.copyUsersStash(name); isDirPath(stash) {
		return stash
	}
	return overlay
}

// syncGames : jeux de cette machine synchronisables, triés : ceux dont les sauvegardes ont une
// empreinte non vide, où qu'elles soient (couche de l'overlay, copie de travail cacheDir/wine, mise
// de côté du mode copy cacheDir/copy-users). Liste commune à --sync et à la route /v1/saves/list de
// l'agent : les deux côtés voient les mêmes jeux.
func (s *Syncer) syncGames() []string {
	candidates := visibleDirs(s.env.SavesDir)
	candidates = append(candidates, visibleDirs(filepath.Join(s.env.CacheDir, "wine"))...)
	candidates = append(candidates, visibleDirs(filepath.Dir(s.copyUsersStash("x")))...)
	seen := map[string]bool{}
	var out []string
	for _, g := range candidates {
		if !ValidGame(g) || seen[g] {
			continue
		}
		seen[g] = true
		users := s.UsersDir(g)
		if saveFingerprint(users, CollectSaveFiles(users)) != "" {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}
