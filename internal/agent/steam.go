package agent

// Jeux installés ajoutés au Steam de cette machine (agent 20) : raccourcis « jeux non-Steam » et leurs
// images. Le manager ne donne qu'un nom de jeu du dossier d'installation, un titre et des images : ni
// chemin, ni commande. shortcuts.vdf n'est écrit que Steam fermé (il le réécrirait) : Steam ouvert, la
// demande est gardée dans steam.json et faite à sa fermeture (steamWatch) ou par POST /v1/steam/restart.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/steam"
	"wsquashfs-launcher/internal/ui"
)

const (
	steamArtMax   = 16 << 20 // taille maximale d'une image reçue
	steamTitleMax = 200      // longueur maximale d'un titre (en caractères)
)

// Délais de POST /v1/steam/restart et de l'attente de la fermeture, et racine de /proc. Variables pour les tests.
var (
	steamProc       = "/proc"
	steamTerminate  = func(pid int) { _ = syscall.Kill(pid, syscall.SIGTERM) }
	steamCloseWait  = 45 * time.Second // fermeture demandée
	steamReturnWait = 10 * time.Second // Steam relancé par sa session (mode Jeu du Steam Deck)
	steamStartWait  = 30 * time.Second // relance par l'agent
	steamPollWait   = 5 * time.Second  // guet de la fermeture, seulement s'il reste des demandes
)

// steamRequest : demande gardée pour un jeu (clé : son chemin). Une seule par jeu, la dernière l'emporte.
type steamRequest struct {
	From   string `json:"from,omitempty"`   // chemin encore inscrit dans le raccourci (jeu renommé depuis)
	Title  string `json:"title,omitempty"`  // "" : nom inchangé
	ID     uint32 `json:"id,omitempty"`     // numéro du raccourci à créer
	Remove bool   `json:"remove,omitempty"` // retirer le raccourci et ses images
}

func steamPendingPath() string { return filepath.Join(agentDir(), "steam.json") }

func steamLoadPending() map[string]steamRequest {
	out := map[string]steamRequest{}
	if data, err := os.ReadFile(steamPendingPath()); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	if out == nil {
		out = map[string]steamRequest{}
	}
	return out
}

func steamSavePending(pending map[string]steamRequest) error {
	if len(pending) == 0 {
		if err := os.Remove(steamPendingPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeJSONAtomic600(steamPendingPath(), pending)
}

func steamClient() steam.Client {
	return steam.Client{Home: os.Getenv("HOME"), Proc: steamProc, Terminate: steamTerminate}
}

// steamState : raccourcis du compte et demandes en attente, lus ensemble (steamMu tenu).
type steamState struct {
	svc     *service
	client  steam.Client
	user    steam.User
	file    *steam.File
	pending map[string]steamRequest
	dirs    map[string]string // dossiers déjà résolus
	exe     string
}

func (s *service) steamOpen() (*steamState, error) {
	st := &steamState{svc: s, client: steamClient(), pending: steamLoadPending(), dirs: map[string]string{}, exe: s.env.Exe()}
	var err error
	if st.user, err = st.client.User(); err != nil {
		return nil, err
	}
	if st.file, err = st.user.Load(); err != nil {
		return nil, err
	}
	return st, nil
}

// imageOf : chemin réel du jeu ouvert par un raccourci, "" si ce n'est pas un jeu du lanceur.
func (st *steamState) imageOf(e steam.Entry) string {
	path := e.Image(filepath.Base(st.exe))
	if path == "" {
		path = e.Image("wsquashfs-launcher")
	}
	if path == "" {
		return ""
	}
	dir := filepath.Dir(path)
	real, ok := st.dirs[dir]
	if !ok {
		var err error
		if real, err = filepath.EvalSymlinks(dir); err != nil {
			real = dir
		}
		st.dirs[dir] = real
	}
	return filepath.Join(real, filepath.Base(path))
}

// entries : raccourcis d'un jeu (chemin réel), renommage en attente compris.
func (st *steamState) entries(path string) []steam.Entry {
	path = cmp.Or(st.pending[path].From, path)
	var out []steam.Entry
	for _, e := range st.file.Entries() {
		if st.imageOf(e) == path {
			out = append(out, e)
		}
	}
	return out
}

// apply : écrit les demandes dans shortcuts.vdf et range les jeux ajoutés dans la collection du lanceur.
// Steam fermé seulement.
func (st *steamState) apply() error {
	changed := false
	var gone, added []uint32
	for _, path := range slices.Sorted(maps.Keys(st.pending)) {
		req := st.pending[path]
		found := st.entries(path)
		if req.Remove {
			for _, e := range found {
				gone = append(gone, e.ID())
				st.file.Remove(e)
				changed = true
			}
			continue
		}
		if len(found) == 0 {
			if req.ID == 0 { // renommage ou icône d'un raccourci retiré entre-temps dans Steam
				continue
			}
			found = append(found, st.file.Add(steam.Shortcut{ID: req.ID, Title: req.Title, Exe: st.exe, Image: path}))
			changed = true
		}
		for _, e := range found {
			if req.Title != "" && e.Title() != req.Title {
				e.SetTitle(req.Title)
				changed = true
			}
			if req.Title != "" { // ajout demandé ; un renommage ou une image ne reclasse pas le jeu
				added = append(added, e.ID())
			}
			if req.From != "" {
				e.SetImage(path)
				changed = true
			}
			if icon := st.user.ArtPath(e.ID(), "icon"); icon != "" && e.Icon() != icon {
				e.SetIcon(icon)
				changed = true
			}
		}
	}
	if (changed || len(added) > 0) && st.client.Running() {
		return errSteamOpen
	}
	if changed {
		if err := st.user.Save(st.file); err != nil {
			return err
		}
	}
	for _, id := range gone {
		if id != 0 {
			if err := st.user.RemoveArt(id); err != nil {
				ui.Warn("images Steam non retirées : " + err.Error())
			}
		}
	}
	if len(added)+len(gone) > 0 {
		// Le jeu est déjà dans Steam : un échec ici est dit, sans annuler l'ajout.
		st.svc.steamShelfErr = ""
		if err := st.user.Collect(added, gone); err != nil {
			st.svc.steamShelfErr = "collection « " + steam.Collection + " » de Steam non mise à jour : " + err.Error()
			ui.Warn(st.svc.steamShelfErr)
		}
	}
	st.pending = map[string]steamRequest{}
	return steamSavePending(nil)
}

var errSteamOpen = errors.New("écriture reportée : Steam est ouvert")

// steamSettle enregistre les demandes, puis les fait si Steam est fermé. Retourne « done » ou « pending ».
func (s *service) steamSettle(st *steamState) (string, error) {
	if err := steamSavePending(st.pending); err != nil {
		return "", err
	}
	if !st.client.Running() {
		err := st.apply()
		if err == nil {
			s.steamErr = ""
			return "done", nil
		}
		if !errors.Is(err, errSteamOpen) {
			return "", err
		}
	}
	s.steamWatch()
	return "pending", nil
}

// steamWatch : guette la fermeture de Steam tant qu'il reste des demandes. steamMu tenu. Seulement dans
// un agent en service (steamWatched).
func (s *service) steamWatch() {
	if s.steamWatching || !s.steamWatched || len(steamLoadPending()) == 0 {
		return
	}
	s.steamWatching = true
	go func() {
		closed := 0
		for {
			time.Sleep(steamPollWait)
			if steamClient().Running() {
				closed = 0
				continue
			}
			// Deux lectures de suite : Steam qui se met à jour s'arrête un instant.
			if closed++; closed < 2 {
				continue
			}
			s.steamMu.Lock()
			again := errors.Is(s.steamApply(), errSteamOpen)
			s.steamWatching = again
			s.steamMu.Unlock()
			if !again {
				return
			}
			closed = 0
		}
	}()
}

// steamApply : fait les demandes en attente (steamMu tenu) ; une erreur est gardée pour GET /v1/steam,
// les demandes restent.
func (s *service) steamApply() error {
	if len(steamLoadPending()) == 0 {
		return nil
	}
	st, err := s.steamOpen()
	if err == nil {
		err = st.apply()
	}
	if err != nil && !errors.Is(err, errSteamOpen) {
		s.steamErr = err.Error()
		ui.Warn("raccourcis Steam non enregistrés : " + err.Error())
	} else if err == nil {
		s.steamErr = ""
	}
	return err
}

// steamResume : au démarrage de l'agent, reprend les demandes restées en attente.
func (s *service) steamResume() {
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	s.steamWatched = true
	if !steamClient().Running() {
		_ = s.steamApply()
	}
	s.steamWatch()
}

// steamFail : réponse d'erreur commune.
func steamFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, steam.ErrAbsent), errors.Is(err, steam.ErrFormat):
		writeDetail(w, http.StatusConflict, err.Error())
	case errors.Is(err, steam.ErrImage):
		writeDetail(w, http.StatusBadRequest, err.Error())
	default:
		writeDetail(w, http.StatusInternalServerError, "raccourcis Steam : "+err.Error())
	}
}

// checkSteamName : image `Jeu.wsquashfs` ou dossier `Jeu.pc`, nom seul. Les caractères qu'une ligne de
// commande interprète entre guillemets sont refusés.
func checkSteamName(name string) string {
	const want = "nom de jeu invalide (Jeu.wsquashfs ou Jeu.pc attendu)"
	if stem, ok := strings.CutSuffix(name, gamesFolderExt); ok {
		if filepath.Base(name) != name || !savesync.ValidGame(stem) {
			return want
		}
	} else if _, msg := checkGamesName(name); msg != "" {
		return want
	}
	if strings.ContainsAny(name, "\"$`") {
		return "nom de jeu non pris en charge par Steam (guillemet, $ ou `)"
	}
	return ""
}

// steamGame : chemin réel du jeu nommé, dans le dossier d'installation. Faux : réponse déjà écrite.
func (s *service) steamGame(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	if msg := checkSteamName(name); msg != "" {
		writeDetail(w, http.StatusBadRequest, msg)
		return "", false
	}
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return "", false
	}
	return filepath.Join(dir, name), true
}

// steamInstalled : le jeu est là, sous la forme de son extension.
func steamInstalled(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return (strings.HasSuffix(path, gamesFolderExt) && fi.IsDir()) || (strings.HasSuffix(path, gamesExt) && fi.Mode().IsRegular())
}

// steamShortcut : un jeu installé présent dans Steam, ou qui attend sa fermeture.
type steamShortcut struct {
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	AppID   uint32   `json:"appid"`
	Pending string   `json:"pending"` // "", add, update, remove
	Art     []string `json:"art"`
}

// steamGet : GET /v1/steam.
func (s *service) steamGet(w http.ResponseWriter, r *http.Request) {
	dir, _, code, msg := s.gamesDir(r.Context())
	if code != 0 {
		writeDetail(w, code, msg)
		return
	}
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	c := steamClient()
	reply := map[string]any{
		"present": true, "running": c.Running(), "playing": s.steamPlaying(c), "restarting": s.steamRestarting,
		"relaunch": true, "managed_by": "", "error": cmp.Or(s.steamErr, s.steamShelfErr), "shortcuts": []steamShortcut{},
	}
	if session, ok := c.Session(); ok && session.ManagedBy != "" {
		reply["relaunch"], reply["managed_by"] = false, session.ManagedBy
	}
	st, err := s.steamOpen()
	switch {
	case errors.Is(err, steam.ErrAbsent):
		reply["present"], reply["error"] = false, err.Error()
	case err != nil:
		reply["error"] = err.Error()
	default:
		reply["shortcuts"] = st.list(dir)
	}
	writeJSON(w, http.StatusOK, reply)
}

// list : jeux installés dans dir qui sont dans Steam, ou en attente, par nom.
func (st *steamState) list(dir string) []steamShortcut {
	art := st.user.Art()
	renamed := map[string]string{}
	for path, req := range st.pending {
		if req.From != "" {
			renamed[req.From] = path
		}
	}
	seen := map[string]bool{}
	out := []steamShortcut{}
	add := func(path, title, pending string, id uint32) {
		if seen[path] || filepath.Dir(path) != dir || !steamInstalled(path) {
			return
		}
		seen[path] = true
		kinds := art[id]
		if kinds == nil {
			kinds = []string{}
		}
		out = append(out, steamShortcut{Name: filepath.Base(path), Title: title, AppID: id, Pending: pending, Art: kinds})
	}
	for _, e := range st.file.Entries() {
		path := st.imageOf(e)
		if path == "" {
			continue
		}
		path = cmp.Or(renamed[path], path)
		title, pending := e.Title(), ""
		if req, ok := st.pending[path]; ok {
			title = cmp.Or(req.Title, title)
			if pending = "update"; req.Remove {
				pending = "remove"
			}
		}
		add(path, title, pending, e.ID())
	}
	for path, req := range st.pending {
		if !req.Remove && req.ID != 0 {
			add(path, req.Title, "add", req.ID)
		}
	}
	slices.SortFunc(out, func(a, b steamShortcut) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func (s *service) steamPlaying(c steam.Client) bool { return len(s.playing()) > 0 || c.GameRunning() }

type steamAddRequest struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// steamAdd : POST /v1/steam/shortcut {name, title}. Ajoute le jeu, ou change le nom affiché d'un jeu déjà
// dans Steam ; son numéro ne change jamais.
func (s *service) steamAdd(w http.ResponseWriter, r *http.Request) {
	var req steamAddRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "corps invalide (name et title attendus)")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || utf8.RuneCountInString(title) > steamTitleMax || strings.ContainsFunc(title, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
		writeDetail(w, http.StatusBadRequest, "titre invalide")
		return
	}
	path, ok := s.steamGame(w, r, req.Name)
	if !ok {
		return
	}
	if !steamInstalled(path) {
		writeDetail(w, http.StatusNotFound, "jeu non installé : "+req.Name)
		return
	}
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	st, err := s.steamOpen()
	if err != nil {
		steamFail(w, err)
		return
	}
	p := st.pending[path]
	id := p.ID
	if found := st.entries(path); len(found) > 0 {
		if id = found[0].ID(); id == 0 {
			writeDetail(w, http.StatusConflict, "raccourci sans numéro : ouvrir puis fermer Steam une fois")
			return
		}
		p.ID = 0
	} else if id == 0 {
		taken := map[uint32]bool{}
		for _, other := range st.pending {
			taken[other.ID] = true
		}
		id = st.file.FreeID(st.exe, title, path, taken)
		p.ID = id
	}
	p.Title, p.Remove = title, false
	st.pending[path] = p
	state, err := s.steamSettle(st)
	if err != nil {
		steamFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appid": id, "state": state})
}

// steamArt : PUT /v1/steam/art?name=&kind= : une image (PNG ou JPEG) d'un jeu présent dans Steam ou en
// attente d'ajout. Écrite tout de suite ; Steam ouvert, il la montre à son prochain démarrage.
func (s *service) steamArt(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !slices.Contains(steam.Kinds, kind) {
		writeDetail(w, http.StatusBadRequest, "type d'image inconnu (cover, banner, hero, logo ou icon attendu)")
		return
	}
	path, ok := s.steamGame(w, r, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, steamArtMax))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeDetail(w, http.StatusRequestEntityTooLarge, "image trop volumineuse (16 Mo au plus)")
		return
	}
	if err != nil {
		writeDetail(w, http.StatusBadRequest, "envoi interrompu")
		return
	}
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	st, err := s.steamOpen()
	if err != nil {
		steamFail(w, err)
		return
	}
	p, waiting := st.pending[path]
	id, found := p.ID, st.entries(path)
	if len(found) > 0 {
		id = found[0].ID()
	}
	if id == 0 || p.Remove {
		writeDetail(w, http.StatusNotFound, "jeu absent de Steam")
		return
	}
	file, err := st.user.PutArt(id, kind, data)
	if err != nil {
		steamFail(w, err)
		return
	}
	if kind == "icon" && len(found) > 0 && found[0].Icon() != file {
		st.pending[path], waiting = p, true
	}
	state := "done"
	if waiting {
		if state, err = s.steamSettle(st); err != nil {
			steamFail(w, err)
			return
		}
	} else if st.client.Running() {
		state = "pending"
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": state})
}

// steamRemove : DELETE /v1/steam/shortcut?name= : retire le raccourci et ses images. Le jeu peut déjà
// être désinstallé.
func (s *service) steamRemove(w http.ResponseWriter, r *http.Request) {
	path, ok := s.steamGame(w, r, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	st, err := s.steamOpen()
	if errors.Is(err, steam.ErrAbsent) {
		writeJSON(w, http.StatusOK, map[string]any{"removed": false, "state": "done"})
		return
	}
	if err != nil {
		steamFail(w, err)
		return
	}
	p, waiting := st.pending[path]
	if len(st.entries(path)) == 0 {
		// Ajout encore en attente : annulé, avec ses images. Sinon, rien à retirer.
		if waiting {
			delete(st.pending, path)
			err = steamSavePending(st.pending)
			if err == nil && p.ID != 0 {
				err = st.user.RemoveArt(p.ID)
			}
			if err != nil {
				steamFail(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": waiting, "state": "done"})
		return
	}
	st.pending[path] = steamRequest{From: p.From, Remove: true}
	state, err := s.steamSettle(st)
	if err != nil {
		steamFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true, "state": state})
}

// steamRenamed : un jeu installé vient d'être renommé ; son raccourci suit le fichier, avec le même
// numéro et le même nom affiché. Le renommage est déjà fait : un échec est seulement signalé.
func (s *service) steamRenamed(from, to string) {
	s.steamMu.Lock()
	defer s.steamMu.Unlock()
	st, err := s.steamOpen()
	if errors.Is(err, steam.ErrAbsent) {
		return
	}
	if err == nil {
		p, waiting := st.pending[from]
		found := st.entries(from)
		if len(found) == 0 && !waiting {
			return
		}
		if len(found) > 0 {
			p.From = cmp.Or(p.From, from)
		}
		delete(st.pending, from)
		st.pending[to] = p
		_, err = s.steamSettle(st)
	}
	if err != nil {
		ui.Warn("renommage : raccourci Steam non mis à jour : " + err.Error())
	}
}

// steamRestart : POST /v1/steam/restart. Ferme Steam, fait les demandes en attente, puis le laisse
// revenir : relancé par sa session (mode Jeu), sinon par l'agent, sauf si un autre programme l'avait ouvert
// comme un jeu. Refusé pendant un jeu.
func (s *service) steamRestart(w http.ResponseWriter, r *http.Request) {
	s.steamMu.Lock()
	if s.steamRestarting {
		s.steamMu.Unlock()
		writeDetail(w, http.StatusConflict, "redémarrage de Steam déjà en cours")
		return
	}
	s.steamRestarting = true
	s.steamMu.Unlock()
	finish := func() {
		s.steamMu.Lock()
		s.steamRestarting = false
		s.steamMu.Unlock()
	}
	relaunching := false
	defer func() {
		if !relaunching {
			finish()
		}
	}()
	c := steamClient()
	if _, err := c.User(); err != nil {
		steamFail(w, err)
		return
	}
	if s.steamPlaying(c) {
		writeDetail(w, http.StatusConflict, "un jeu est en cours")
		return
	}
	session, open := c.Session()
	if !open && c.Running() {
		writeDetail(w, http.StatusConflict, "Steam démarre ou se ferme : réessayer dans un instant")
		return
	}
	if open {
		// Même si le manager abandonne la requête : Steam à moitié fermé serait pire.
		if err := c.Close(context.WithoutCancel(r.Context()), session, steamCloseWait); err != nil {
			writeDetail(w, http.StatusGatewayTimeout, err.Error())
			return
		}
	}
	s.steamMu.Lock()
	err := s.steamApply()
	s.steamMu.Unlock()
	if open && session.ManagedBy == "" {
		relaunching = true
		go func() {
			defer finish()
			s.steamRelaunch(c, session)
		}()
	}
	if err != nil && !errors.Is(err, errSteamOpen) {
		steamFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closed": open, "relaunch": relaunching, "managed_by": session.ManagedBy})
}

// steamRelaunch : attend que Steam revienne seul, sinon le relance comme il l'avait été.
func (s *service) steamRelaunch(c steam.Client, session steam.Session) {
	back := func(wait time.Duration) bool {
		for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(min(wait/20+1, 250*time.Millisecond)) {
			if c.Running() {
				return true
			}
		}
		return c.Running()
	}
	if back(steamReturnWait) {
		return
	}
	err := c.Start(session)
	if err == nil && !back(steamStartWait) {
		err = errors.New("il n'a pas redémarré")
	}
	if err != nil {
		s.steamMu.Lock()
		s.steamErr = "Steam fermé, relance impossible : " + err.Error()
		s.steamMu.Unlock()
		ui.Warn("Steam fermé, relance impossible : " + err.Error())
	}
}
