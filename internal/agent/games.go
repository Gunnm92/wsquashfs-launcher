package agent

// Installation des images .wsquashfs par wsquashfs-manager (routes /v1/games/*, http.go).
// L'image est envoyée par morceaux reprenables : PUT avec offset = taille déjà reçue (fichier
// « <nom>.part »), puis POST commit qui vérifie l'empreinte et renomme. Le dossier d'installation est
// toujours un dossier roms déclaré sur cette machine (agent.json) ou l'un de ses sous-dossiers, liens
// symboliques résolus : l'agent n'installe jamais ailleurs.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wsquashfs-launcher/internal/download"
	"wsquashfs-launcher/internal/filetree"
	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/ui"
)

const (
	gamesFreeMargin = 1 << 30 // espace libre gardé après l'image : 1 Gio
	gamesExt        = ".wsquashfs"
	gamesPartExt    = ".wsquashfs.part"
	gamesFolderExt  = ".pc"            // dossier de jeu (GET /v1/games/list, champ folders, agent 14)
	gamesPutTimeout = 10 * time.Minute // délai de lecture d'un envoi (ReadTimeout de l'agent : 60 s)
)

// gamesRoots : dossiers roms déclarés qui existent, liens résolus. Un dossier absent (disque ou partage
// non monté) est écarté : rien n'est écrit à sa place. La racine du système aussi : elle ouvrirait tout
// le disque. Les dossiers roms ne changent que par une commande locale (--setup roms, --pair roms).
func gamesRoots(roms []string) []string {
	var out []string
	for _, root := range roms {
		if real, err := filepath.EvalSymlinks(root); err == nil && filepath.IsAbs(real) && real != "/" && isDirPath(real) {
			out = append(out, real)
		}
	}
	return out
}

// gamesRefused : message d'un dossier refusé (400).
func gamesRefused(dir string, roms []string) string {
	return "dossier hors des dossiers roms de l'agent : " + dir + " (déclarés : " + strings.Join(roms, ", ") + ")"
}

// gamesDirCheck : dossier choisi (absolu, existant, dans un dossier roms déclaré après résolution des
// liens). Retourne le chemin réel.
func gamesDirCheck(dir string, roms []string) (string, int, string) {
	if !filepath.IsAbs(dir) {
		return "", http.StatusBadRequest, "chemin absolu requis"
	}
	if _, err := os.Stat(dir); err != nil {
		return "", http.StatusBadRequest, "dossier introuvable : " + dir
	}
	if !isDirPath(dir) {
		return "", http.StatusBadRequest, "pas un dossier : " + dir
	}
	return gamesVerify(dir, roms)
}

// gamesVerify : dossier prévu (qui peut ne pas encore exister), dans un dossier roms déclaré ; code
// HTTP et message si refusé.
func gamesVerify(dir string, roms []string) (string, int, string) {
	real, ok := filetree.UnderRoots(dir, gamesRoots(roms))
	if !ok {
		return "", http.StatusBadRequest, gamesRefused(dir, roms)
	}
	return real, 0, ""
}

// collectGameDirs : dir (profondeur depth) et ses sous-dossiers jusqu'à maxDepth. Les liens
// symboliques ne sont pas suivis (DirEntry.IsDir est faux pour un lien) ; les dossiers cachés sont ignorés.
func collectGameDirs(dir string, depth, maxDepth int, out map[string]bool) {
	out[dir] = true
	if depth >= maxDepth {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			collectGameDirs(filepath.Join(dir, e.Name()), depth+1, maxDepth, out)
		}
	}
}

// countGameImages : nombre de fichiers .wsquashfs réguliers directement dans dir.
func countGameImages(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), gamesExt) {
			n++
		}
	}
	return n
}

// detectGamesDir : dossier d'installation par défaut : parmi les dossiers roms déclarés et leurs
// sous-dossiers (3 niveaux au plus), celui qui contient directement le plus d'images .wsquashfs ; à
// égalité, le premier par ordre alphabétique. Aucune image : win/ du premier dossier roms s'il existe,
// sinon ce dossier lui-même. "" sans dossier roms utilisable. Les liens symboliques ne sont pas suivis
// (sauf le dossier roms lui-même) et les dossiers cachés sont ignorés.
func detectGamesDir(roms []string) string {
	roots := gamesRoots(roms)
	if len(roots) == 0 {
		return ""
	}
	dirs := map[string]bool{}
	for _, root := range roots {
		collectGameDirs(root, 0, 3, dirs)
	}
	best, bestN := roots[0], 0
	if win := filepath.Join(roots[0], "win"); dirs[win] {
		best = win
	}
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		if n := countGameImages(d); n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

// gamesDetect, gamesInfoWait : recherche du dossier, et attente de /v1/info quand aucun résultat
// n'est encore connu. Variables : remplacées dans les tests.
var (
	gamesDetect   = detectGamesDir
	gamesInfoWait = time.Second
)

// gamesDetected : dossier détecté. La recherche parcourt des dossiers qui peuvent être sur un NAS
// (disques à réveiller, plusieurs minutes s'il est chargé) : elle tourne à part, une à la fois, sans
// verrou, et son résultat sert sans limite de durée. Elle ne repart que sans résultat (démarrage,
// gamesForget), après un changement des dossiers roms déclarés, ou si le dossier trouvé a disparu.
// Attente jusqu'à la fin de ctx ("" alors).
func (s *service) gamesDetected(ctx context.Context, roms []string) string {
	known := func() (string, time.Time, bool) {
		s.gamesMu.Lock()
		defer s.gamesMu.Unlock()
		return s.gamesDetectedDir, s.gamesDetectedAt, s.gamesDetectedDir != "" && slices.Equal(s.gamesDetectedRoms, roms)
	}
	if dir, at, ok := known(); ok {
		if isDirPath(dir) {
			return dir
		}
		s.gamesForget(at)
	}
	for ctx.Err() == nil {
		s.gamesMu.Lock()
		if s.gamesDetectedDir != "" && slices.Equal(s.gamesDetectedRoms, roms) {
			defer s.gamesMu.Unlock()
			return s.gamesDetectedDir
		}
		if s.gamesDetecting == nil {
			done := make(chan struct{})
			s.gamesDetecting = done
			go func() {
				dir := gamesDetect(roms)
				s.gamesMu.Lock()
				s.gamesDetectedDir, s.gamesDetectedRoms, s.gamesDetectedAt = dir, roms, time.Now()
				s.gamesDetecting = nil
				s.gamesMu.Unlock()
				close(done)
			}()
		}
		running := s.gamesDetecting
		s.gamesMu.Unlock()
		select {
		case <-running:
		case <-ctx.Done():
			return ""
		}
		if len(gamesRoots(roms)) == 0 { // dossier démonté pendant la recherche
			return ""
		}
	}
	return ""
}

// gamesForget : oublie le dossier détecté à l'instant at (un résultat plus récent est gardé) ; la
// prochaine demande relance la recherche.
func (s *service) gamesForget(at time.Time) {
	s.gamesMu.Lock()
	defer s.gamesMu.Unlock()
	if !s.gamesDetectedAt.After(at) {
		s.gamesDetectedDir = ""
	}
}

// gamesDir : dossier d'installation effectif (absolu, sans liens, dans un dossier roms déclaré). Le
// choix manuel (games_dir) l'emporte s'il est valide, sinon la détection, attendue jusqu'à la fin de
// ctx. set : choix manuel en vigueur. agent.json est relu : --setup roms prend effet tout de suite.
func (s *service) gamesDir(ctx context.Context) (dir string, set bool, code int, msg string) {
	cfg := loadConfig()
	if cfg.GamesDir != "" {
		if real, c, _ := gamesDirCheck(cfg.GamesDir, cfg.Roms); c == 0 {
			return real, true, 0, ""
		}
	}
	if len(gamesRoots(cfg.Roms)) == 0 {
		return "", false, http.StatusBadRequest, "aucun dossier roms utilisable (déclarés : " + strings.Join(cfg.Roms, ", ") +
			") : le déclarer sur la machine par wsquashfs-launcher --setup roms DOSSIER"
	}
	detected := s.gamesDetected(ctx, cfg.Roms)
	if detected == "" {
		return "", false, http.StatusServiceUnavailable, "recherche du dossier des jeux en cours"
	}
	dir, code, msg = gamesVerify(detected, cfg.Roms)
	return dir, false, code, msg
}

// gamesDirRefreshed : gamesDir pour la liste des jeux relue sur demande (refresh=1). Un dossier détecté avant cette demande et qui
// n'a ni image ni envoi en cours est recherché de nouveau : des images ont pu arriver ailleurs.
func (s *service) gamesDirRefreshed(ctx context.Context) (dir string, set bool, code int, msg string) {
	asked := time.Now()
	dir, set, code, msg = s.gamesDir(ctx)
	if code != 0 || set || countGameImages(dir) > 0 || hasGamePart(dir) {
		return dir, set, code, msg
	}
	s.gamesForget(asked)
	return s.gamesDir(ctx)
}

// hasGamePart : dir contient un envoi à terminer (.part).
func hasGamePart(dir string) bool {
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return strings.HasSuffix(e.Name(), gamesPartExt) })
}

// gamesFree : octets disponibles sur le système de fichiers de dir (ou de son plus proche ancêtre).
func gamesFree(dir string) int64 {
	anc := filetree.Ancestor(dir)
	if anc == "" {
		return 0
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(anc, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// checkGamesName : nom d'image seul (sans dossier), en .wsquashfs, dont la tige est un nom de jeu valide.
// Retourne le nom, ou un message d'erreur (400).
func checkGamesName(name string) (string, string) {
	const want = "nom d'image invalide (Jeu.wsquashfs attendu)"
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "\\\x00") {
		return "", want
	}
	stem, ok := strings.CutSuffix(name, gamesExt)
	if !ok || !savesync.ValidGame(stem) {
		return "", want
	}
	return name, ""
}

// regularSize : taille d'un fichier ordinaire (sans suivre les liens) ; faux sinon.
func regularSize(p string) (int64, bool) {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return 0, false
	}
	return fi.Size(), true
}

// takeUpload : réserve le nom pour un envoi (un seul envoi à la fois par nom).
func (s *service) takeUpload(name string) bool {
	s.gamesMu.Lock()
	defer s.gamesMu.Unlock()
	if s.uploads == nil {
		s.uploads = map[string]bool{}
	}
	if s.uploads[name] {
		return false
	}
	s.uploads[name] = true
	return true
}

func (s *service) releaseUpload(name string) {
	s.gamesMu.Lock()
	defer s.gamesMu.Unlock()
	delete(s.uploads, name)
}

// gamesList : GET /v1/games/list[?refresh=1]. Dossier absent : listes vides, espace du premier parent
// existant. Sans refresh (relecture périodique du manager), aucun autre dossier n'est parcouru.
func (s *service) gamesList(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"
	find := s.gamesDir
	if refresh {
		find = s.gamesDirRefreshed
	}
	dir, set, code, msg := find(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	type gameFile struct {
		Name    string  `json:"name"`
		Size    int64   `json:"size"`
		MTime   int64   `json:"mtime"`
		Version *string `json:"version,omitempty"` // absent : pas encore lue
	}
	type partFile struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	type folderEntry struct {
		Name    string  `json:"name"`
		MTime   int64   `json:"mtime"`
		Version *string `json:"version,omitempty"`
	}
	games, parts, folders := []gameFile{}, []partFile{}, []folderEntry{}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			// Dossier de jeu `Jeu.pc` (lancé tel quel, sans image) : nom et date seulement, sans
			// parcourir son contenu. Un lien n'est pas suivi.
			if isGameFolder(e) {
				if info, err := e.Info(); err == nil {
					folders = append(folders, folderEntry{Name: e.Name(), MTime: info.ModTime().Unix()})
				}
				continue
			}
			if !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			switch {
			case strings.HasSuffix(e.Name(), gamesPartExt):
				parts = append(parts, partFile{Name: e.Name(), Size: info.Size()})
			case strings.HasSuffix(e.Name(), gamesExt):
				games = append(games, gameFile{Name: e.Name(), Size: info.Size(), MTime: info.ModTime().Unix()})
			}
		}
	}
	paths := make([]string, 0, len(games)+len(folders))
	for _, g := range games {
		paths = append(paths, filepath.Join(dir, g.Name))
	}
	for _, f := range folders {
		paths = append(paths, filepath.Join(dir, f.Name))
	}
	versions := s.gamesVersions(paths)
	for i := range games {
		if v, ok := versions[filepath.Join(dir, games[i].Name)]; ok {
			games[i].Version = &v
		}
	}
	for i := range folders {
		if v, ok := versions[filepath.Join(dir, folders[i].Name)]; ok {
			folders[i].Version = &v
		}
	}
	roms := loadConfig().Roms
	writeJSON(w, http.StatusOK, map[string]any{
		"versions": s.env.GameVersion != nil,
		"dir":      dir, "set": set, "free": gamesFree(dir), "games": games, "parts": parts, "folders": folders,
		"system": gamesSystem(roms, dir), "others": s.gamesOthers(r.Context(), roms, dir, refresh),
	})
}

type gamesDirRequest struct {
	Dir string `json:"dir"`
}

// gamesSetDir : POST /v1/games/dir {"dir": "<absolu>"} ou {"dir": ""} (retour à la détection).
func (s *service) gamesSetDir(w http.ResponseWriter, r *http.Request) {
	var req gamesDirRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "requête illisible")
		return
	}
	manual := ""
	if req.Dir != "" {
		if _, code, msg := gamesDirCheck(req.Dir, loadConfig().Roms); code != 0 {
			writeDetail(w, code, msg)
			return
		}
		manual = filepath.Clean(req.Dir)
	}
	if _, err := updateConfig(func(cfg *Config) error { cfg.GamesDir = manual; return nil }); err != nil {
		writeDetail(w, http.StatusInternalServerError, "configuration non enregistrée")
		return
	}
	s.gamesForget(time.Now()) // détection refaite au besoin
	dir, set, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "set": set})
}

// gamesPart : GET /v1/games/part?name=. Taille du .part (0 sans envoi), image installée ou non et sa taille.
func (s *service) gamesPart(w http.ResponseWriter, r *http.Request) {
	name, msg := checkGamesName(r.URL.Query().Get("name"))
	if msg != "" {
		writeDetail(w, http.StatusBadRequest, msg)
		return
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	partSize, _ := regularSize(filepath.Join(dir, name+".part"))
	size, installed := regularSize(filepath.Join(dir, name))
	if !installed {
		size = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"part_size": partSize, "installed": installed, "size": size})
}

// gamesPut : PUT /v1/games/file?name=&offset= (en-tête X-Wsq-Total-Size) : ajoute le corps au .part.
// Le décalage doit être la taille déjà reçue (409 sinon, avec part_size pour reprendre).
func (s *service) gamesPut(w http.ResponseWriter, r *http.Request) {
	name, msg := checkGamesName(r.URL.Query().Get("name"))
	if msg != "" {
		writeDetail(w, http.StatusBadRequest, msg)
		return
	}
	total, err := strconv.ParseInt(r.Header.Get("X-Wsq-Total-Size"), 10, 64)
	if err != nil || total <= 0 {
		writeDetail(w, http.StatusBadRequest, "taille totale attendue (en-tête X-Wsq-Total-Size)")
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 || offset > total {
		writeDetail(w, http.StatusBadRequest, "décalage invalide")
		return
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	if _, installed := regularSize(filepath.Join(dir, name)); installed {
		writeDetail(w, http.StatusConflict, "déjà installé")
		return
	}
	if !s.takeUpload(name) {
		writeDetail(w, http.StatusConflict, "envoi en cours")
		return
	}
	defer s.releaseUpload(name)
	part := filepath.Join(dir, name+".part")
	cur, isFileOK := regularSize(part)
	if _, err := os.Lstat(part); err == nil && !isFileOK {
		writeDetail(w, http.StatusConflict, "fichier d'envoi invalide (pas un fichier ordinaire)")
		return
	}
	if offset != cur {
		writeJSON(w, http.StatusConflict, map[string]any{"detail": "décalage", "part_size": cur})
		return
	}
	remaining := total - offset
	if free := gamesFree(dir); remaining > free-gamesFreeMargin {
		writeJSON(w, http.StatusInsufficientStorage, map[string]any{"detail": "espace insuffisant", "free": free})
		return
	}
	// O_NOFOLLOW : un lien posé entre le contrôle et l'ouverture ne sera pas suivi.
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "fichier d'envoi impossible : "+err.Error())
		return
	}
	defer f.Close()
	// Un morceau peut être long : délai de lecture propre à cet envoi.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(gamesPutTimeout))
	r.Body = http.MaxBytesReader(w, r.Body, remaining)
	_, err = io.Copy(f, r.Body)
	// Ce qui a été reçu reste sur disque : c'est la reprise.
	serr := f.Sync()
	size := cur
	if fi, e := f.Stat(); e == nil {
		size = fi.Size()
	}
	if err == nil && serr != nil {
		err = serr
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"detail": "corps au-delà de la taille annoncée", "part_size": size})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": "envoi interrompu", "part_size": size})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"part_size": size})
}

type gamesCommitRequest struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// syncDirPath : fsync du dossier (la création du fichier final est sur disque).
func syncDirPath(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// gamesCommit : POST /v1/games/commit {name, size, sha256}. Vérifie la taille et l'empreinte du .part,
// puis le range en image installée. Empreinte fausse : le .part est supprimé (422).
func (s *service) gamesCommit(w http.ResponseWriter, r *http.Request) {
	var req gamesCommitRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "requête illisible")
		return
	}
	name, msg := checkGamesName(req.Name)
	if msg != "" {
		writeDetail(w, http.StatusBadRequest, msg)
		return
	}
	want := strings.ToLower(req.SHA256)
	if _, err := hex.DecodeString(want); err != nil || len(want) != 64 {
		writeDetail(w, http.StatusBadRequest, "empreinte sha256 attendue (64 caractères hexadécimaux)")
		return
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	if !s.takeUpload(name) {
		writeDetail(w, http.StatusConflict, "envoi en cours")
		return
	}
	defer s.releaseUpload(name)
	final := filepath.Join(dir, name)
	part := final + ".part"
	fi, err := os.Lstat(part)
	if errors.Is(err, fs.ErrNotExist) {
		writeDetail(w, http.StatusNotFound, "aucun envoi en cours pour "+name)
		return
	}
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "envoi illisible")
		return
	}
	if !fi.Mode().IsRegular() {
		writeDetail(w, http.StatusConflict, "fichier d'envoi invalide (pas un fichier ordinaire)")
		return
	}
	if fi.Size() != req.Size {
		writeJSON(w, http.StatusConflict, map[string]any{"detail": "taille", "part_size": fi.Size()})
		return
	}
	got, err := download.SHA256(part)
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "lecture de l'envoi impossible")
		return
	}
	if got != want {
		_ = os.Remove(part)
		writeDetail(w, http.StatusUnprocessableEntity, "empreinte incorrecte, envoi à refaire")
		return
	}
	if _, err := os.Lstat(final); err == nil {
		writeDetail(w, http.StatusConflict, "déjà installé")
		return
	}
	if err := os.Rename(part, final); err != nil {
		writeDetail(w, http.StatusInternalServerError, "installation impossible : "+err.Error())
		return
	}
	syncDirPath(dir)
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "size": fi.Size()})
}

// gamesDelete : DELETE /v1/games/file?name= : supprime l'image installée et son .part. Jeu monté,
// lancé ou verrouillé : 409.
func (s *service) gamesDelete(w http.ResponseWriter, r *http.Request) {
	name, msg := checkGamesName(r.URL.Query().Get("name"))
	if msg != "" {
		writeDetail(w, http.StatusBadRequest, msg)
		return
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	if !s.takeUpload(name) {
		writeDetail(w, http.StatusConflict, "envoi en cours")
		return
	}
	defer s.releaseUpload(name)
	lock, ok := s.env.LockIdleGame(strings.TrimSuffix(name, gamesExt))
	if !ok {
		writeDetail(w, http.StatusConflict, "jeu monté ou en cours")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	removed := false
	for _, p := range []string{filepath.Join(dir, name), filepath.Join(dir, name+".part")} {
		switch err := os.Remove(p); {
		case err == nil:
			removed = true
		case !errors.Is(err, fs.ErrNotExist):
			writeDetail(w, http.StatusInternalServerError, "suppression impossible : "+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

// gamesRenameRequest : corps de POST /v1/games/rename (agent 18).
type gamesRenameRequest struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Folder bool   `json:"folder"`
}

// renameCheck : nom de jeu d'un renommage (sans extension). Image : `<nom>.wsquashfs` valide ; dossier
// (folder) : nom de jeu valide. Retourne un message d'erreur (400) ou "". Les contextes dossier: et
// switch: n'ont pas de jeu à renommer.
func renameCheck(name string, folder bool) string {
	if strings.HasPrefix(name, "dossier:") || strings.HasPrefix(name, "switch:") {
		return "nom de jeu refusé : " + name
	}
	if folder {
		if !savesync.ValidGame(name) {
			return "nom de dossier invalide (nom de jeu attendu)"
		}
		return ""
	}
	_, msg := checkGamesName(name + gamesExt)
	return msg
}

// gamesRename : POST /v1/games/rename, corps {from, to, folder}. Renomme l'image installée (ou le dossier
// `.pc`) et le contexte du jeu (sauvegardes, identité, synchro) du nom from vers to. Jeu monté, lancé
// ou verrouillé sous l'un des deux noms : 409 ; cible déjà présente : 409 ; contexte déjà sous la
// nouvelle clé : 409 (rien n'est touché). renamed faux si rien n'était installé sous from : le contexte
// est traité quand même. Copie absente sous from mais déjà présente sous to (bon type) : déjà renommée
// (stockage partagé avec le manager) ; le contexte est renommé, already vrai, la cible n'est pas refusée.
func (s *service) gamesRename(w http.ResponseWriter, r *http.Request) {
	var req gamesRenameRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "corps invalide (from, to et folder attendus)")
		return
	}
	for _, n := range []string{req.From, req.To} {
		if msg := renameCheck(n, req.Folder); msg != "" {
			writeDetail(w, http.StatusBadRequest, msg)
			return
		}
	}
	if req.From == req.To {
		writeDetail(w, http.StatusBadRequest, "nouveau nom identique à l'ancien")
		return
	}
	ext := gamesExt
	if req.Folder {
		ext = gamesFolderExt
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	oldName, newName := req.From+ext, req.To+ext
	if !s.takeUpload(oldName) {
		writeDetail(w, http.StatusConflict, "envoi en cours")
		return
	}
	defer s.releaseUpload(oldName)
	if !s.takeUpload(newName) {
		writeDetail(w, http.StatusConflict, "envoi en cours")
		return
	}
	defer s.releaseUpload(newName)
	// Même clé (changement de présentation seul, F1 22 -> F1® 22 (2022)) : un seul verrou.
	sy := s.env.Syncer()
	stems := []string{req.From}
	if sy.NameKey(req.From) != sy.NameKey(req.To) {
		stems = append(stems, req.To)
	}
	for _, stem := range stems {
		lock, ok := s.env.LockIdleGame(stem)
		if !ok {
			writeDetail(w, http.StatusConflict, "jeu monté ou en cours")
			return
		}
		if lock != nil {
			defer lock.Close()
		}
	}
	src, dst := filepath.Join(dir, oldName), filepath.Join(dir, newName)
	fi, srcErr := os.Lstat(src)
	if srcErr != nil && !errors.Is(srcErr, fs.ErrNotExist) {
		writeDetail(w, http.StatusInternalServerError, "lecture impossible : "+srcErr.Error())
		return
	}
	installed := srcErr == nil
	if installed && (req.Folder != fi.IsDir() || (!req.Folder && !fi.Mode().IsRegular())) {
		writeDetail(w, http.StatusBadRequest, "type inattendu : "+oldName)
		return
	}
	// Copie non installée sous from, et contexte de la clé de from porté par une copie installée sous un
	// autre nom : rien à renommer ici, le contexte n'est pas touché (renommé par la copie elle-même).
	if !installed {
		if id, ok := sy.LoadIdentity(sy.NameKey(req.From)); ok && id.Name != req.From {
			writeJSON(w, http.StatusOK, map[string]any{
				"renamed": false, "moved": false, "from_key": sy.NameKey(req.From), "to_key": sy.NameKey(req.From),
			})
			return
		}
	}
	// Copie absente sous from mais déjà présente sous to avec le bon type : le manager (ou une rejouée) l'a
	// déjà renommée, stockage partagé. Rien n'est touché sur les fichiers ; seul le contexte est renommé.
	already := false
	if !installed {
		if fi2, err := os.Lstat(dst); err == nil {
			already = req.Folder == fi2.IsDir() && (req.Folder || fi2.Mode().IsRegular())
		}
	}
	partSuffix := ""
	if !req.Folder {
		partSuffix = ".part"
	}
	for _, p := range []string{dst, dst + partSuffix} {
		if already {
			break
		}
		switch _, err := os.Lstat(p); {
		case err == nil:
			writeDetail(w, http.StatusConflict, "cible déjà présente")
			return
		case !errors.Is(err, fs.ErrNotExist):
			writeDetail(w, http.StatusInternalServerError, "vérification impossible : "+err.Error())
			return
		}
	}
	var backup string
	if s.env.BackupDir != nil {
		backup = s.env.BackupDir()
	}
	res, err := sy.RenameContext(req.From, req.To, backup)
	if errors.Is(err, savesync.ErrContextExists) {
		writeDetail(w, http.StatusConflict, "contexte déjà présent sous la nouvelle clé")
		return
	}
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "renommage du contexte impossible : "+err.Error())
		return
	}
	if installed {
		if err := os.Rename(src, dst); err != nil {
			detail := "renommage de l'image impossible : " + err.Error()
			if !res.Moved {
				writeDetail(w, http.StatusInternalServerError, detail)
				return
			}
			if _, rbErr := sy.RenameContext(req.To, req.From, backup); rbErr != nil {
				detail += " ; contexte non ramené : " + rbErr.Error()
			}
			writeDetail(w, http.StatusInternalServerError, detail)
			return
		}
	}
	if err := sy.RenameImageRecord(res.ToKey, req.From, req.To); err != nil {
		// Le jeu est renommé : le chemin sera réécrit à son prochain lancement.
		ui.Warn("renommage : chemin d'image de " + res.ToKey + " non mis à jour : " + err.Error())
	}
	if installed || already {
		s.steamRenamed(src, dst)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"renamed": installed, "moved": res.Moved, "already": already, "from_key": res.FromKey, "to_key": res.ToKey,
	})
}
