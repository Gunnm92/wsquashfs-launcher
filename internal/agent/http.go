package agent

// Routes HTTPS de l'agent (voir agent.go). Chaque route appelle une action du
// lanceur ou une lecture de dossier borné ; aucune commande fournie par le
// client, aucun chemin hors des dossiers roms/ ou des runners installés.
// Les routes sont réparties par famille : pair_http.go, actions.go,
// runner.go, saves.go, games.go, steam.go et config.go (réglages du manager).

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"wsquashfs-launcher/internal/filetree"
	"wsquashfs-launcher/internal/savesync"
)

const doctorTTL = 5 * time.Minute

type service struct {
	env      Env
	cfg      Config
	logOn    bool
	trial    sync.Mutex // un essai à la fois
	logMu    sync.Mutex // une ligne de journal à la fois
	updating sync.Mutex // une mise à jour du lanceur à la fois (POST /v1/update)
	docMu    sync.Mutex
	configMu sync.Mutex // PUT /v1/config/* : lecture de la sha puis écriture, une à la fois
	docOut   []byte
	docAt    time.Time
	pairMu   sync.Mutex // POST /v1/pair : un code consommé à la fois
	// Installation des images (games.go) : dossier détecté (gamesDetected ; gamesDetecting : fermé à la
	// fin de la recherche en cours, nil sans recherche), envois en cours par nom.
	gamesMu           sync.Mutex
	gamesDetectedDir  string
	gamesDetectedRoms []string // dossiers roms déclarés au moment de la recherche
	gamesDetectedAt   time.Time
	gamesDetecting    chan struct{}
	uploads           map[string]bool
	// Jeux hors du dossier d'installation (others.go) : dernière liste, dossiers lus, lecture en cours.
	others        []gameOther
	othersKey     []string
	othersReading chan struct{}
	// Versions des jeux installés (versions.go), par chemin ; versionsReading : lecture en cours.
	versions        map[string]gameVersionEntry
	versionsReading bool
	// Raccourcis Steam (steam.go). steamWatched : agent en service, il guette la fermeture de Steam.
	steamMu         sync.Mutex
	steamWatched    bool
	steamWatching   bool
	steamRestarting bool
	steamErr        string // dernier échec d'une demande en attente
	steamShelfErr   string // dernier échec de la collection (le jeu, lui, est ajouté)
}

func (s *Server) newService(cfg Config, logOn bool) *service {
	return &service{env: s.env, cfg: cfg, logOn: logOn}
}

// httpServer : routes, authentification et trace.
func (s *service) httpServer() *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", s.pairRoute) // hors du contrôle de jeton : le code d'association
	mux.HandleFunc("GET /v1/info", s.auth(s.info))
	mux.HandleFunc("GET /v1/doctor", s.auth(s.doctor))
	mux.HandleFunc("GET /v1/config", s.auth(s.configGet))
	mux.HandleFunc("PUT /v1/config/defaults", s.auth(s.configDefaultsPut))
	mux.HandleFunc("PUT /v1/config/optiscaler", s.auth(s.configOptiscalerPut))
	mux.HandleFunc("POST /v1/trial", s.auth(s.trialRoute))
	mux.HandleFunc("POST /v1/maintenance", s.auth(s.maintenance))
	mux.HandleFunc("POST /v1/update", s.auth(s.update))
	mux.HandleFunc("GET /v1/runner/list", s.auth(s.runnerList))
	mux.HandleFunc("GET /v1/runner/tar", s.auth(s.runnerTar))
	mux.HandleFunc("GET /v1/saves/list", s.syncMachine(s.savesList))
	mux.HandleFunc("GET /v1/saves/tar", s.syncMachine(s.savesGet))
	mux.HandleFunc("PUT /v1/saves/tar", s.syncMachine(s.savesPut))
	mux.HandleFunc("DELETE /v1/saves/tar", s.syncMachine(s.savesDelete))
	mux.HandleFunc("POST /v1/saves/state", s.syncMachine(s.savesState))
	mux.HandleFunc("GET /v1/saves/dirs", s.syncMachine(s.savesDirs))
	mux.HandleFunc("PUT /v1/saves/dirs", s.syncMachine(s.savesDirPut))
	mux.HandleFunc("DELETE /v1/saves/dirs", s.syncMachine(s.savesDirDelete))
	mux.HandleFunc("PUT /v1/saves/manager", s.syncMachine(s.savesManagerPut))
	mux.HandleFunc("GET /v1/games/list", s.auth(s.gamesList))
	mux.HandleFunc("POST /v1/games/dir", s.auth(s.gamesSetDir))
	mux.HandleFunc("GET /v1/games/part", s.auth(s.gamesPart))
	mux.HandleFunc("PUT /v1/games/file", s.auth(s.gamesPut))
	mux.HandleFunc("POST /v1/games/commit", s.auth(s.gamesCommit))
	mux.HandleFunc("DELETE /v1/games/file", s.auth(s.gamesDelete))
	mux.HandleFunc("POST /v1/games/rename", s.auth(s.gamesRename))
	mux.HandleFunc("GET /v1/steam", s.auth(s.steamGet))
	mux.HandleFunc("POST /v1/steam/shortcut", s.auth(s.steamAdd))
	mux.HandleFunc("DELETE /v1/steam/shortcut", s.auth(s.steamRemove))
	mux.HandleFunc("PUT /v1/steam/art", s.auth(s.steamArt))
	mux.HandleFunc("POST /v1/steam/restart", s.auth(s.steamRestart))
	var h http.Handler = mux
	if s.logOn {
		h = s.logged(mux)
	}
	// ReadTimeout borne la lecture de la requête seulement : net/http lève le
	// délai en lançant sa lecture de fond, un essai long garde son contexte
	// (TestReadTimeoutKeepsLongRequestAlive).
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 20 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
}

// auth : le jeton « Bearer » doit être celui d'une machine associée (agent.json, relu à chaque
// requête : un --pair forget ou reset prend effet tout de suite). Si l'en-tête X-Wsq-Machine est
// présent, il doit être l'identifiant de cette machine-là.
func (s *service) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := machineForToken(loadConfig().Machines, r.Header.Get("Authorization"))
		if !ok {
			writeDetail(w, http.StatusUnauthorized, "jeton refusé")
			return
		}
		if id := r.Header.Get("X-Wsq-Machine"); id != "" && id != m.ID {
			writeDetail(w, http.StatusUnauthorized, "jeton refusé")
			return
		}
		next(w, r)
	}
}

// machineForToken : la machine dont le SHA-256 de jeton égale celui du jeton présenté (en-tête
// Authorization « Bearer »). La comparaison est à temps constant, toutes les machines sont lues.
func machineForToken(machines []Machine, authorization string) (Machine, bool) {
	token, ok := strings.CutPrefix(authorization, "Bearer ")
	if !ok || token == "" {
		return Machine{}, false
	}
	sum := sha256.Sum256([]byte(token))
	got := hex.EncodeToString(sum[:])
	var found Machine
	match := false
	for _, m := range machines {
		if subtle.ConstantTimeCompare([]byte(got), []byte(m.TokenSHA256)) == 1 && !match {
			found, match = m, true
		}
	}
	return found, match
}

// logged : trace (date, méthode, chemin, code, durée, raison d'un refus) ; jamais le jeton ni les
// paramètres. Le journal trop gros est mis de côté (rotateOwnLog) : l'agent tourne des semaines.
func (s *service) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		line := fmt.Sprintf("%s %s %s %d %dms", start.Format(time.DateTime), r.Method, r.URL.Path, rec.code,
			time.Since(start).Milliseconds())
		if rec.detail != "" {
			line += " : " + rec.detail
		}
		s.logMu.Lock()
		defer s.logMu.Unlock()
		fmt.Fprintln(os.Stderr, oneLine(line))
		rotateOwnLog(filetree.LogMax)
	})
}

// oneLine : caractères de contrôle remplacés : un chemin ou un nom reçu n'ajoute pas de ligne au journal.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// rotateOwnLog : met de côté agent.log au-delà de limit, seulement si cet agent y écrit (pas
// « --agent run log » dans un terminal). Un échec ne gêne pas l'agent : réessayé à la requête suivante.
func rotateOwnLog(limit int64) {
	out, err := os.Stderr.Stat()
	if err != nil || out.Size() <= limit {
		return
	}
	if st, err := os.Stat(agentLogPath()); err == nil && os.SameFile(out, st) {
		_ = filetree.RotateLog(agentLogPath(), limit)
	}
}

type statusRecorder struct {
	http.ResponseWriter
	code   int
	detail string // raison d'un refus (writeDetail)
}

// Unwrap : http.ResponseController atteint la connexion ; sans lui, les délais des longs transferts
// (sauvegardes, images) ne seraient pas posés quand la trace est active.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeDetail(w http.ResponseWriter, code int, detail string) {
	if rec, ok := w.(*statusRecorder); ok {
		rec.detail = detail
	}
	writeJSON(w, code, map[string]string{"detail": detail})
}

func (s *service) info(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	// "" tant que la première recherche du dossier dure : l'état de la machine n'attend pas le NAS.
	ctx, cancel := context.WithTimeout(r.Context(), gamesInfoWait)
	defer cancel()
	gamesDir, gamesSet, _, _ := s.gamesDir(ctx)
	// manager : empreinte du manager déclaré ("" sans déclaration) ; manager_ui : adresse de son
	// interface et manager_public son adresse publique, reçues avec la déclaration ("" : inconnue ;
	// le manager se redéclare si elles diffèrent des siennes) ; auto : synchro
	// automatique avec le manager.
	cfg := savesync.LoadConfig()
	manager, managerUI, managerPublic := "", "", ""
	if p, ok := savesync.ManagerPeer(cfg); ok {
		manager, managerUI, managerPublic = p.Fingerprint, p.UI, p.PublicURL
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         agentVersion,
		"host":            host,
		"user":            agentOwner(),
		"launcher":        s.env.Exe(),
		"roms":            loadConfig().Roms,
		"session_process": s.cfg.Session,
		"os":              osID("/etc/os-release"),
		"games_dir":       gamesDir,
		"games_dir_set":   gamesSet,
		"manager":         manager,
		"manager_ui":      managerUI,
		"manager_public":  managerPublic,
		"auto":            cfg.Auto,
		"build":           s.build(),
		"playing":         s.playing(),
		"controllers":     s.controllers(),
	})
}

// osID : valeur de ID= dans un os-release (guillemets retirés, minuscules) ; "linux" si le fichier
// est absent ou sans ID.
func osID(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "linux"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ID="); ok {
			if id := strings.ToLower(strings.Trim(strings.TrimSpace(v), `"'`)); id != "" {
				return id
			}
		}
	}
	return "linux"
}

// doctor : --doctor json, mis en cache quelques minutes.
func (s *service) doctor(w http.ResponseWriter, r *http.Request) {
	s.docMu.Lock()
	defer s.docMu.Unlock()
	if s.docOut == nil || r.URL.Query().Get("refresh") == "1" || time.Since(s.docAt) > doctorTTL {
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, s.env.Exe(), "--doctor", "json").Output()
		if len(out) == 0 {
			writeDetail(w, http.StatusServiceUnavailable, "rapport --doctor indisponible")
			return
		}
		s.docOut, s.docAt = out, time.Now()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.docOut)
}

// resolveImage : chemin relatif à un dossier roms/ configuré → fichier réel.
// Refuse les chemins absolus, « .. », les liens qui sortent des dossiers et
// tout ce qui n'est pas une image .wsquashfs.
func (s *service) resolveImage(rel string) (string, int, string) {
	if rel == "" || strings.HasPrefix(rel, "/") {
		return "", http.StatusBadRequest, "chemin invalide"
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", http.StatusBadRequest, "chemin invalide"
		}
	}
	if !strings.HasSuffix(rel, ".wsquashfs") {
		return "", http.StatusBadRequest, "pas une image .wsquashfs"
	}
	for _, root := range loadConfig().Roms {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		real, err := filepath.EvalSymlinks(filepath.Join(realRoot, rel))
		if err != nil {
			continue
		}
		if within(real, realRoot) && isFile(real) {
			return real, 0, ""
		}
	}
	return "", http.StatusNotFound, "image introuvable : " + rel
}

// within : vrai si p est base ou un chemin dessous.
func within(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
