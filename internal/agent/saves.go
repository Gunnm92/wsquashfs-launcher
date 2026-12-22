package agent

// Les routes /v1/saves/* (synchro --sync, internal/savesync) lisent et écrivent les
// sauvegardes de partie, bornées au périmètre de internal/savesync : jamais hors de
// users/, jamais les caches ni les comptes système.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"wsquashfs-launcher/internal/savesync"
)

// savesTransferTimeout : délai d'un transfert d'archive de sauvegardes, reçue (ReadTimeout de
// l'agent : 60 s, trop court pour une grosse sauvegarde ou un réseau lent) ou envoyée (sans limite sinon).
const savesTransferTimeout = 10 * time.Minute

// maxBody : taille maximale d'une archive reçue (--sync).
func (s *service) maxBody() int64 {
	if s.env.MaxBody != nil {
		if n := s.env.MaxBody(); n > 0 {
			return n
		}
	}
	return savesync.DefaultMaxBody
}

// syncMachine : authentification, puis identifiant de la machine cliente obligatoire
// (en-tête X-Wsq-Machine) : l'état de synchro est tenu par machine.
func (s *service) syncMachine(next http.HandlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		if !savesync.ValidID(r.Header.Get("X-Wsq-Machine")) {
			writeDetail(w, http.StatusBadRequest, "identifiant de machine absent ou invalide")
			return
		}
		next(w, r)
	})
}

// savesList : jeux à sauvegardes, plus ceux qui ont un état pour cette machine.
func (s *service) savesList(w http.ResponseWriter, r *http.Request) {
	machine := r.Header.Get("X-Wsq-Machine")
	// Jeux avec un état pour cette machine : listés même vides (la synchro doit le savoir).
	withState := map[string]bool{}
	if entries, err := os.ReadDir(filepath.Join(s.env.Syncer().StateRoot(), machine)); err == nil {
		for _, e := range entries {
			if g, ok := strings.CutSuffix(e.Name(), ".json"); ok {
				withState[g] = true
			}
		}
	}
	// Même liste que --sync (syncNames : jeux, dossiers déclarés, jeux Switch), plus ce qui n'a
	// qu'un état pour cette machine.
	names := map[string]bool{}
	for _, g := range s.env.Syncer().Names() {
		names[g] = true
	}
	for g := range withState {
		names[g] = true
	}
	games := []savesync.RemoteSave{}
	for name := range names {
		t, err := s.env.Syncer().TargetOf(name)
		if err != nil {
			continue
		}
		files := t.Files()
		fp := t.Fingerprint(files)
		if fp == "" && !withState[name] {
			continue
		}
		st := savesync.LoadState(s.env.Syncer().StateRoot(), machine, name)
		label, appid := t.Label, ""
		if !strings.HasPrefix(name, "dossier:") && !strings.HasPrefix(name, "switch:") {
			label = name
			if id, ok := s.env.Syncer().LoadIdentity(name); ok {
				appid = id.AppID
				if id.Name != "" {
					label = id.Name
				}
			}
		}
		game := t.Game(files)
		games = append(games, savesync.RemoteSave{Name: name, Label: label, AppID: appid, Dir: t.RelDir(), Fingerprint: fp, Content: t.Content(files), Newest: savesync.NewestSave(files), Size: savesync.SaveSize(files), State: st.Fingerprint,
			GameSize: &game.Size, GameNewest: game.Newest, GameContent: game.Content})
	}
	slices.SortFunc(games, func(a, b savesync.RemoteSave) int { return cmp.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, map[string]any{"games": games})
}

// savesGet : archive des sauvegardes d'un jeu (tar.gz). L'archive est écrite dans un fichier
// temporaire d'abord : l'empreinte et le profil partent dans les en-têtes, avant le corps, et le
// jeu n'est verrouillé que le temps de l'écrire, pas celui de l'envoi (client lent ou mis en veille).
func (s *service) savesGet(w http.ResponseWriter, r *http.Request) {
	game := s.env.Syncer().SavedKey(r.URL.Query().Get("game"))
	t, err := s.env.Syncer().TargetOf(game)
	if err != nil {
		writeSyncTargetErr(w, err)
		return
	}
	lock, ok := t.Lock()
	if !ok {
		writeDetail(w, http.StatusConflict, "jeu en cours")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	files := t.Files()
	if len(files) == 0 {
		writeDetail(w, http.StatusNotFound, "aucune sauvegarde pour ce jeu")
		return
	}
	fp := t.Fingerprint(files)
	tmp, err := s.env.Syncer().TempFile("wsq-sync-*.tar.gz")
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "erreur interne de l'agent")
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	profile, err := t.WriteArchive(tmp, files)
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "archive impossible : "+game)
		return
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "erreur interne de l'agent")
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		writeDetail(w, http.StatusInternalServerError, "erreur interne de l'agent")
		return
	}
	if lock != nil {
		lock.Close()
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(savesTransferTimeout))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Length", fmt.Sprint(size))
	w.Header().Set("X-Wsq-Fingerprint", fp)
	if profile != "" {
		w.Header().Set("X-Wsq-Profile", profile)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, tmp)
}

// savesPut : reçoit une archive et remplace le périmètre du jeu. Si le périmètre local a changé
// depuis la dernière synchro avec cette machine, il est archivé d'abord (dossier backups) : c'est
// la version perdante du conflit, rien ne doit disparaître. Sans archive, rien n'est remplacé.
// L'archive est reçue en entier dans un fichier temporaire avant de verrouiller le jeu : un client lent
// ou mis en veille n'empêche pas de le lancer. Jeu lancé entre-temps : 409, rien de remplacé.
func (s *service) savesPut(w http.ResponseWriter, r *http.Request) {
	game := s.env.Syncer().SavedKey(r.URL.Query().Get("game"))
	t, err := s.env.Syncer().TargetOf(game)
	if errors.Is(err, savesync.ErrAbsent) && r.Header.Get(savesync.DirHeader) != "" {
		// Dossier déclaré sur l'envoyeur, pas ici : déclaré avec son chemin (à partir de HOME), comme
		// un jeu reçu pour la première fois.
		rel, uerr := url.PathUnescape(r.Header.Get(savesync.DirHeader))
		if uerr != nil {
			writeDetail(w, http.StatusBadRequest, "chemin du dossier illisible")
			return
		}
		t, err = s.env.Syncer().DeclareFromPeer(game, rel)
		if err != nil && !errors.Is(err, savesync.ErrAbsent) && !errors.Is(err, savesync.ErrInvalid) {
			writeDetail(w, http.StatusBadRequest, "dossier non déclaré ici : "+err.Error())
			return
		}
	}
	if err != nil {
		writeSyncTargetErr(w, err)
		return
	}
	machine := r.Header.Get("X-Wsq-Machine")
	// Jeu déjà en cours : refusé avant de recevoir quoi que ce soit.
	lock, ok := t.Lock()
	if lock != nil {
		lock.Close()
	}
	if !ok {
		writeDetail(w, http.StatusConflict, "jeu en cours")
		return
	}
	tmp, err := s.env.Syncer().TempFile("wsq-recu-*.tar.gz")
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "erreur interne de l'agent")
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(savesTransferTimeout))
	if _, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, s.maxBody())); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeDetail(w, http.StatusRequestEntityTooLarge, "archive trop volumineuse")
			return
		}
		writeDetail(w, http.StatusBadRequest, "archive refusée : "+err.Error())
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		writeDetail(w, http.StatusInternalServerError, "erreur interne de l'agent")
		return
	}
	lock, ok = t.Lock()
	if !ok {
		writeDetail(w, http.StatusConflict, "jeu en cours")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	cur := t.Fingerprint(t.Files())
	archived := ""
	if cur != "" && cur != savesync.LoadState(s.env.Syncer().StateRoot(), machine, game).Fingerprint {
		// Le membre est le nom réel du dossier : une mise de côté (mode copy) ne s'appelle pas « users ».
		path, err := t.ArchiveLocal()
		if err != nil {
			writeDetail(w, http.StatusInternalServerError, "archivage de la version locale impossible, rien remplacé")
			return
		}
		archived = path
	}
	if err := t.Apply(tmp, r.Header.Get("X-Wsq-Profile")); err != nil {
		writeDetail(w, http.StatusBadRequest, "archive refusée : "+err.Error())
		return
	}
	fp := t.Fingerprint(t.Files())
	for _, key := range stateKeysOf(machine) {
		if err := savesync.SaveState(s.env.Syncer().StateRoot(), key, game, fp); err != nil {
			writeDetail(w, http.StatusInternalServerError, "état de synchro non enregistré")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"fingerprint": fp, "archived": archived})
}

// stateKeysOf : clés sous lesquelles l'état de synchro d'un appelant est tenu. Le manager (pair
// déclaré par PUT /v1/saves/manager, identifiant de ses envois) l'est aussi sous savesync.PeerID : c'est
// la clé que lit --sync auto à la sortie d'un jeu (savesync/sync_auto.go).
func stateKeysOf(machine string) []string {
	keys := []string{machine}
	if peer, ok := savesync.ManagerPeer(savesync.LoadConfig()); ok && peer.MachineID == machine {
		if key := savesync.PeerID(peer); savesync.ValidID(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// savesDelete : supprime les sauvegardes d'un jeu sur cette machine (le manager, par l'agent). Le
// périmètre est archivé d'abord (dossier backups) : si l'archivage échoue, rien n'est effacé. Seuls
// les fichiers du périmètre partent, puis les dossiers devenus vides ; caches et autres fichiers
// restent. L'état de synchro de la machine appelante pour ce jeu est effacé ; ceux des autres machines
// restent.
//
// discard=1 (agent 16, suppression définitive : le manager garde sa propre copie) : pas d'archive de
// sécurité, et les archives d'effacement déjà présentes pour ce jeu sont supprimées (`dropped`), même
// s'il n'y a plus de sauvegarde.
func (s *service) savesDelete(w http.ResponseWriter, r *http.Request) {
	game := s.env.Syncer().SavedKey(r.URL.Query().Get("game"))
	discard := r.URL.Query().Get("discard") == "1"
	reply := func(archived string, removed int) {
		body := map[string]any{"archived": archived, "removed": removed}
		if discard {
			dropped, err := s.env.Syncer().DropBackups(game)
			if err != nil {
				writeDetail(w, http.StatusInternalServerError, "archives d'effacement non supprimées ("+err.Error()+")")
				return
			}
			body["dropped"] = dropped
		}
		writeJSON(w, http.StatusOK, body)
	}
	t, err := s.env.Syncer().TargetOf(game)
	if errors.Is(err, savesync.ErrAbsent) {
		// Rien de déclaré ici : rien à supprimer (comme un jeu sans sauvegarde).
		reply("", 0)
		return
	}
	if err != nil {
		writeSyncTargetErr(w, err)
		return
	}
	machine := r.Header.Get("X-Wsq-Machine")
	lock, ok := t.Lock()
	if !ok {
		writeDetail(w, http.StatusConflict, "jeu en cours")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	files := t.Files()
	if len(files) == 0 {
		if err := s.removeStateKeys(machine, game); err != nil {
			writeDetail(w, http.StatusInternalServerError, "état de synchro non supprimé")
			return
		}
		reply("", 0)
		return
	}
	archived := ""
	if !discard {
		if archived, err = t.ArchiveLocal(); err != nil {
			writeDetail(w, http.StatusInternalServerError, "archivage impossible, rien supprimé")
			return
		}
	}
	removed, err := t.RemoveFiles(files)
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "suppression impossible ("+err.Error()+"), archive : "+archived)
		return
	}
	if err := s.removeStateKeys(machine, game); err != nil {
		writeDetail(w, http.StatusInternalServerError, "état de synchro non supprimé, archive : "+archived)
		return
	}
	reply(archived, removed)
}

// removeStateKeys : efface l'état de synchro d'un appelant pour ce jeu (toutes ses clés, voir stateKeysOf).
func (s *service) removeStateKeys(machine, game string) error {
	for _, key := range stateKeysOf(machine) {
		if err := savesync.RemoveState(s.env.Syncer().StateRoot(), key, game); err != nil {
			return err
		}
	}
	return nil
}

// savesState : la machine cliente confirme l'empreinte commune après une réception. Refusé si le
// jeu a changé sur cette machine entre-temps.
func (s *service) savesState(w http.ResponseWriter, r *http.Request) {
	var req savesync.StateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "requête illisible")
		return
	}
	game := s.env.Syncer().SavedKey(req.Game)
	t, err := s.env.Syncer().TargetOf(game)
	if err != nil {
		writeSyncTargetErr(w, err)
		return
	}
	cur := t.Fingerprint(t.Files())
	if cur != req.Fingerprint {
		writeDetail(w, http.StatusConflict, "le jeu a changé sur cette machine depuis la lecture : relancer --sync")
		return
	}
	for _, key := range stateKeysOf(r.Header.Get("X-Wsq-Machine")) {
		if err := savesync.SaveState(s.env.Syncer().StateRoot(), key, game, cur); err != nil {
			writeDetail(w, http.StatusInternalServerError, "état de synchro non enregistré")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"fingerprint": cur})
}

// writeSyncTargetErr : réponse d'erreur de syncTargetOf (400 nom invalide, 404 absent d'ici).
func writeSyncTargetErr(w http.ResponseWriter, err error) {
	code, msg := syncTargetHTTP(err)
	writeDetail(w, code, msg)
}

// ── Dossiers déclarés (manager) ─────────────────────────────────────────

// syncDirsReply : dossiers déclarés et dossier d'Eden détecté ("" si absent), chemins donnés à
// partir de HOME (« .local/share/x »).
func syncDirsReply() map[string]any {
	dirs := []savesync.Dir{}
	for _, d := range savesync.LoadConfig().Dirs {
		dirs = append(dirs, savesync.Dir{Name: d.Name, Path: savesync.HomeRel(d.Path)})
	}
	return map[string]any{"dirs": dirs, "eden": savesync.HomeRel(savesync.EdenDataDir())}
}

// savesDirs : GET /v1/saves/dirs.
func (s *service) savesDirs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, syncDirsReply())
}

// savesDirPut : PUT /v1/saves/dirs {name, path} : déclare (ou remplace) un dossier à synchroniser,
// sous HOME. Répond la liste à jour.
func (s *service) savesDirPut(w http.ResponseWriter, r *http.Request) {
	var req savesync.Dir
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "requête illisible")
		return
	}
	var invalid error
	_, err := savesync.UpdateConfig(func(cfg savesync.Config) (savesync.Config, error) {
		cfg, invalid = savesync.AddDir(cfg, strings.TrimSpace(req.Name), strings.TrimSpace(req.Path))
		return cfg, invalid
	})
	if invalid != nil {
		writeDetail(w, http.StatusBadRequest, invalid.Error())
		return
	}
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "configuration non enregistrée")
		return
	}
	writeJSON(w, http.StatusOK, syncDirsReply())
}

// savesManagerPut : PUT /v1/saves/manager {name, url, public, token, fingerprint, ui} : le manager se déclare comme
// pair de cette machine (sync.json, Manager). Remplace le manager déclaré précédemment. Répond son
// empreinte et l'état de la synchro automatique.
func (s *service) savesManagerPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		Public      string `json:"public"` // facultatif : adresse essayée quand url ne répond pas
		Token       string `json:"token"`
		Fingerprint string `json:"fingerprint"`
		UI          string `json:"ui"` // facultatif : adresse de l'interface web, pour --tray
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeDetail(w, http.StatusBadRequest, "requête illisible")
		return
	}
	peerURL, err := savesync.ManagerURL(req.URL)
	if err != nil {
		writeDetail(w, http.StatusBadRequest, err.Error())
		return
	}
	publicURL := ""
	if req.Public != "" {
		if publicURL, err = savesync.ManagerURL(req.Public); err != nil {
			writeDetail(w, http.StatusBadRequest, "adresse publique : "+err.Error())
			return
		}
	}
	if !savesync.ValidToken(req.Token) {
		writeDetail(w, http.StatusBadRequest, "jeton du manager absent ou mal formé")
		return
	}
	if !savesync.ValidFingerprint(req.Fingerprint) {
		writeDetail(w, http.StatusBadRequest, "empreinte du manager invalide (64 caractères hexadécimaux)")
		return
	}
	ui, err := managerUIURL(req.UI)
	if err != nil {
		writeDetail(w, http.StatusBadRequest, err.Error())
		return
	}
	name := cleanMachineName(req.Name)
	if name == "" {
		name = peerURL
	}
	peer := savesync.Peer{
		Name:        name,
		URL:         peerURL,
		PublicURL:   publicURL,
		Token:       req.Token,
		Fingerprint: strings.ToUpper(req.Fingerprint),
		Manager:     true,
		MachineID:   r.Header.Get("X-Wsq-Machine"),
		UI:          ui,
	}
	cfg, err := savesync.UpdateConfig(func(cfg savesync.Config) (savesync.Config, error) {
		kept := []savesync.Peer{}
		for _, p := range cfg.Peers {
			if !p.Manager {
				kept = append(kept, p)
			}
		}
		cfg.Peers = kept
		return savesync.AddPeer(cfg, peer), nil
	})
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "configuration non enregistrée")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"manager": peer.Fingerprint, "auto": cfg.Auto})
}

// savesDirDelete : DELETE /v1/saves/dirs?name= : retire la déclaration (les fichiers restent).
func (s *service) savesDirDelete(w http.ResponseWriter, r *http.Request) {
	_, err := savesync.UpdateConfig(func(cfg savesync.Config) (savesync.Config, error) {
		cfg, found := savesync.RemoveDir(cfg, r.URL.Query().Get("name"))
		if !found {
			return cfg, savesync.ErrAbsent
		}
		return cfg, nil
	})
	if errors.Is(err, savesync.ErrAbsent) {
		writeDetail(w, http.StatusNotFound, "dossier inconnu")
		return
	}
	if err != nil {
		writeDetail(w, http.StatusInternalServerError, "configuration non enregistrée")
		return
	}
	writeJSON(w, http.StatusOK, syncDirsReply())
}

// managerUIURL : adresse de l'interface du manager (PUT /v1/saves/manager, champ ui) : "" (non
// donnée) ou une URL http(s) avec hôte, 512 caractères au plus.
func managerUIURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("adresse de l'interface du manager invalide (http(s)://hôte[:port][/chemin])")
	}
	return u.String(), nil
}

// syncTargetHTTP : code HTTP d'une erreur de TargetOf.
func syncTargetHTTP(err error) (int, string) {
	if errors.Is(err, savesync.ErrAbsent) {
		return http.StatusNotFound, "absent de cette machine (dossier non déclaré, ou Eden absent)"
	}
	return http.StatusBadRequest, "jeu invalide"
}
