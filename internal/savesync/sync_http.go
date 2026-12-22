package savesync

// Client de la synchro (--sync) : parle aux routes /v1/saves/* d'une autre machine (internal/agent/saves.go).
// La machine qui lance --sync fait tout : elle lit la liste distante, puis reçoit ou envoie.
// Le certificat distant est épinglé (empreinte du code d'association), pas la chaîne de confiance.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wsquashfs-launcher/internal/filetree"
	"wsquashfs-launcher/internal/ui"
)

// Peer : une machine distante, telle qu'elle est enregistrée dans sync.json.
type Peer struct {
	Name        string `json:"name"`
	URL         string `json:"url"`   // https://hôte:port
	Token       string `json:"token"` // jeton durable de cette machine chez l'autre (jamais le secret du code)
	Fingerprint string `json:"fingerprint"`
	Manager     bool   `json:"manager,omitempty"` // wsquashfs-manager : déclaré par lui (PUT /v1/saves/manager), cible de --sync auto
	MachineID   string `json:"machine,omitempty"` // manager : identifiant qu'il porte dans X-Wsq-Machine de ses envois (agent, PUT /v1/saves/manager)
	UI          string `json:"ui,omitempty"`      // manager : adresse de son interface web (--tray, « Ouvrir le manager »)
}

// Config : sync.json (identifiant de cette machine et machines associées).
type Config struct {
	ID    string `json:"id"`
	Peers []Peer `json:"peers"`
	Dirs  []Dir  `json:"dirs,omitempty"` // dossiers déclarés (--sync dir add), synchronisés comme des jeux
	Auto  bool   `json:"auto,omitempty"` // --sync auto on : synchro avec le manager (envoi à la sortie d'un jeu, réception)
}

// ManagerPeer : le pair déclaré par le manager (Manager), s'il y en a un.
func ManagerPeer(cfg Config) (Peer, bool) {
	for _, p := range cfg.Peers {
		if p.Manager {
			return p, true
		}
	}
	return Peer{}, false
}

// syncConfigPath : ~/.config/wsquashfs/sync.json (XDG_CONFIG_HOME respecté).
func syncConfigPath() string {
	base := configHome()
	return filepath.Join(base, "wsquashfs", "sync.json")
}

// newSyncID : identifiant aléatoire de cette machine (16 octets, hexadécimal).
// Depuis Go 1.24, rand.Read ne renvoie jamais d'erreur (le programme s'arrête si le système ne fournit pas d'aléa).
func newSyncID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// LoadConfig : sync.json ; identifiant créé s'il manque (sans écrire le fichier).
func LoadConfig() Config {
	var cfg Config
	if data, err := os.ReadFile(syncConfigPath()); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if !ValidID(cfg.ID) {
		cfg.ID = newSyncID()
	}
	return cfg
}

// SaveConfig : remplace sync.json en entier. Pour en changer une partie : UpdateConfig.
func SaveConfig(cfg Config) error {
	return filetree.WithLock(syncConfigPath(), func() error { return writeConfig(cfg) })
}

// UpdateConfig : relit sync.json, le change et l'écrit sous verrou : l'agent, l'icône et la ligne de
// commande peuvent l'écrire en même temps sans effacer le changement d'un autre. Erreur de change :
// rien n'est écrit. Retourne ce que change a rendu.
func UpdateConfig(change func(Config) (Config, error)) (Config, error) {
	var cfg Config
	err := filetree.WithLock(syncConfigPath(), func() error {
		var err error
		if cfg, err = change(LoadConfig()); err != nil {
			return err
		}
		return writeConfig(cfg)
	})
	return cfg, err
}

// writeConfig : écriture atomique, droits 600, verrou tenu par l'appelant.
func writeConfig(cfg Config) error {
	path := syncConfigPath()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encodage de la configuration de synchro : %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

var (
	pairTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	pairFPRe    = regexp.MustCompile(`^[0-9A-Fa-f]{64}$`)
)

// ValidToken : jeton d'association bien formé (lettres, chiffres, _ et -).
func ValidToken(token string) bool { return pairTokenRe.MatchString(token) }

// ValidFingerprint : empreinte de certificat bien formée (64 caractères hexadécimaux).
func ValidFingerprint(fp string) bool { return pairFPRe.MatchString(fp) }

// ParsePairCode : code d'association wsq://JETON@HÔTE:PORT#EMPREINTE (sortie de --pair).
// Le nom de la machine n'est pas dans le code : il reste vide.
func ParsePairCode(code string) (Peer, error) {
	const scheme = "wsq://"
	if !strings.HasPrefix(code, scheme) {
		return Peer{}, errors.New("code d'association : il doit commencer par wsq://")
	}
	rest, fp, ok := strings.Cut(code[len(scheme):], "#")
	if !ok {
		return Peer{}, errors.New("code d'association : empreinte (#…) absente")
	}
	token, hostPort, ok := strings.Cut(rest, "@")
	if !ok || token == "" {
		return Peer{}, errors.New("code d'association : jeton (wsq://JETON@…) absent")
	}
	if !pairTokenRe.MatchString(token) {
		return Peer{}, errors.New("code d'association : jeton mal formé")
	}
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil || host == "" {
		return Peer{}, errors.New("code d'association : hôte:port attendu")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return Peer{}, errors.New("code d'association : port invalide")
	}
	if !pairFPRe.MatchString(fp) {
		return Peer{}, errors.New("code d'association : empreinte invalide (64 caractères hexadécimaux)")
	}
	return Peer{
		URL:         "https://" + net.JoinHostPort(host, portStr),
		Token:       token,
		Fingerprint: strings.ToUpper(fp),
	}, nil
}

// ManagerURL : adresse du manager telle qu'elle est gardée, https://hôte:port (port obligatoire, sans
// chemin ni requête). Erreur sinon.
func ManagerURL(raw string) (string, error) {
	const msg = "adresse du manager : https://hôte:port attendue"
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" ||
		(u.Path != "" && u.Path != "/") {
		return "", errors.New(msg)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New(msg)
	}
	return "https://" + u.Host, nil
}

// ErrBusy : un jeu est en cours d'utilisation sur la machine distante (409).
var ErrBusy = errors.New("jeu en cours sur la machine distante")

// ErrCertPin : le certificat distant n'a pas l'empreinte du code d'association.
var ErrCertPin = errors.New("empreinte du certificat différente")

// unreachableError : la machine distante ne répond pas (réseau, délai, serveur arrêté).
type unreachableError struct{ err error }

func (e *unreachableError) Error() string { return "machine injoignable : " + e.err.Error() }
func (e *unreachableError) Unwrap() error { return e.err }

// IsUnreachable : vrai si la machine distante est injoignable (et non refusante).
func IsUnreachable(err error) bool {
	var u *unreachableError
	return errors.As(err, &u)
}

// Client : client HTTPS d'une machine distante ; id est celui de cette machine.
type Client struct {
	s    *Syncer
	peer Peer
	id   string
	http *http.Client
	slow *http.Client // réception d'une archive : en-têtes attendus plus longtemps (Env.FetchHeaderTimeout)
}

// Délais par défaut (Env.HeaderTimeout, Env.FetchHeaderTimeout) : attente des en-têtes d'une réponse,
// au-delà de laquelle la machine est dite injoignable ; et, pour la seule réception d'une archive
// (GET /v1/saves/tar), plus longue : l'agent écrit toute l'archive avant de répondre, une grosse
// sauvegarde est longue à compresser.
const (
	defaultHeaderTimeout      = 30 * time.Second
	defaultFetchHeaderTimeout = 10 * time.Minute
	defaultStallTimeout       = 30 * time.Second // Env.StallTimeout (sync_stall.go)
)

// RemoteSave : un jeu tel que la machine le voit pour la synchro (routes /v1/saves/list, partagées
// entre l'agent qui la sert et ce client).
type RemoteSave struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"` // nom d'affichage : identité du jeu (sinon la clé), dossier déclaré, jeu Switch
	AppID       string `json:"appid,omitempty"` // numéro Steam de l'identité (agent 17)
	Dir         string `json:"dir,omitempty"`   // dossier déclaré : chemin à partir de HOME (propagé à la cible)
	Fingerprint string `json:"fingerprint"`
	Content     string `json:"content"` // empreinte de contenu, sans les dates ("" : inconnue)
	Newest      int64  `json:"newest"`
	Size        int64  `json:"size"`
	State       string `json:"state"`
	// Partie seule, sans les fichiers hors partie (agent 21 ; GameSize nil : agent plus ancien)
	GameSize    *int64 `json:"game_size,omitempty"`
	GameNewest  int64  `json:"game_newest,omitempty"`
	GameContent string `json:"game_content,omitempty"`
}

// StateRequest : corps de POST /v1/saves/state (confirmation de l'empreinte commune).
type StateRequest struct {
	Game        string `json:"game"`
	Fingerprint string `json:"fingerprint"`
}

// NewClient : client pour une machine distante (délai de connexion de 3 s). Voir NewClientDial.
func (s *Syncer) NewClient(peer Peer, id string) *Client {
	return s.NewClientDial(peer, id, 3*time.Second)
}

// NewClientDial : NewClient avec le délai de connexion donné (sortie de jeu : court, sync_auto.go).
// TLS 1.3 ; le certificat est accepté si son empreinte SHA-256 (DER) est celle du code d'association.
func (s *Syncer) NewClientDial(peer Peer, id string, dial time.Duration) *Client {
	want := strings.ToUpper(peer.Fingerprint)
	tr := &http.Transport{
		Proxy:                 nil, // réseau local : pas de proxy d'environnement
		DialContext:           (&net.Dialer{Timeout: dial}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: orDuration(s.env.HeaderTimeout, defaultHeaderTimeout),
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// La chaîne de confiance n'existe pas (certificat auto-signé) : c'est l'empreinte
			// épinglée qui fait foi, dans VerifyPeerCertificate.
			InsecureSkipVerify: true,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 {
					return ErrCertPin
				}
				sum := sha256.Sum256(raw[0])
				if strings.ToUpper(hex.EncodeToString(sum[:])) != want {
					return ErrCertPin
				}
				return nil
			},
		},
	}
	// Même transport, seul le délai des en-têtes change.
	slow := tr.Clone()
	slow.ResponseHeaderTimeout = orDuration(s.env.FetchHeaderTimeout, defaultFetchHeaderTimeout)
	return &Client{s: s, peer: peer, id: id, http: &http.Client{Transport: tr}, slow: &http.Client{Transport: slow}}
}

// label : nom de la machine pour les messages (le nom, à défaut l'adresse).
func (c *Client) label() string {
	if c.peer.Name != "" {
		return c.peer.Name
	}
	return c.peer.URL
}

// Do : requête authentifiée. Un statut autre que 200 devient une erreur (statusError).
// body et headers sont facultatifs ; le corps peut être un flux.
func (c *Client) Do(method, path string, query url.Values, body io.Reader, headers map[string]string) (*http.Response, error) {
	return c.doWith(c.http, method, path, query, body, headers)
}

// doWith : do avec le client donné (c.http, ou c.slow pour la réception d'une archive).
func (c *Client) doWith(hc *http.Client, method, path string, query url.Values, body io.Reader, headers map[string]string) (*http.Response, error) {
	resp, err := c.raw(hc, method, path, query, body, headers)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, c.statusError(resp)
	}
	return resp, nil
}

// raw : requête authentifiée, réponse rendue telle quelle (tout code de statut). Une machine qui ne
// répond pas, ou un certificat qui n'a pas l'empreinte du code, sont des erreurs.
func (c *Client) raw(hc *http.Client, method, path string, query url.Values, body io.Reader, headers map[string]string) (*http.Response, error) {
	u := c.peer.URL + path
	if query != nil {
		u += "?" + query.Encode()
	}
	stall := orDuration(c.s.env.StallTimeout, defaultStallTimeout)
	ctx, cancel := context.WithCancelCause(context.Background()) // annulé par stallRecv.Close, ou ici en cas d'échec
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	sending := &stallTimer{cancel: cancel}
	if req.Body != nil && req.Body != http.NoBody { // ContentLength déjà posé par NewRequest
		tail := stall + orDuration(c.s.env.HeaderTimeout, defaultHeaderTimeout)
		req.Body = &stallSend{ReadCloser: req.Body, timer: sending, d: stall, tail: tail}
	}
	req.Header.Set("Authorization", "Bearer "+c.peer.Token)
	req.Header.Set("X-Wsq-Machine", c.id)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	sending.stop() // réponse reçue ou échec : le corps envoyé ne compte plus
	if err != nil {
		if errors.Is(context.Cause(ctx), errStalled) {
			err = errStalled
		}
		cancel(nil)
		if errors.Is(err, ErrCertPin) {
			return nil, fmt.Errorf("%s : empreinte du certificat différente (machine réinstallée ? refaire --pair puis --sync wsq://…)", c.label())
		}
		return nil, &unreachableError{err: err}
	}
	resp.Body = &stallRecv{ReadCloser: resp.Body, ctx: ctx, timer: &stallTimer{cancel: cancel}, d: stall}
	return resp, nil
}

// ErrPairCode : le code d'association est refusé (expiré, déjà utilisé, ou faux) : 401 de POST /v1/pair.
var ErrPairCode = errors.New("code d'association expiré ou déjà utilisé : relancer --pair sur l'autre machine")

// ErrPairOld : l'autre machine n'a pas la route d'association : son lanceur est trop ancien.
var ErrPairOld = errors.New("lanceur trop ancien sur l'autre machine : --update là-bas, puis --pair")

// pairReply : réponse de POST /v1/pair : le jeton durable de cette machine et le nom d'hôte distant.
type pairReply struct {
	Token string
	Host  string
}

// pair : échange le code d'association (le secret, dans c.peer.Token) contre un jeton durable propre à
// cette machine. Le nom d'hôte local est envoyé pour que l'autre machine l'affiche.
func (c *Client) Pair() (pairReply, error) {
	name, _ := os.Hostname()
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return pairReply{}, fmt.Errorf("encodage de la demande d'association : %w", err)
	}
	resp, err := c.raw(c.http, http.MethodPost, "/v1/pair", nil, bytes.NewReader(body),
		map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return pairReply{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return pairReply{}, ErrPairCode
	case http.StatusNotFound:
		return pairReply{}, ErrPairOld
	default:
		return pairReply{}, c.statusError(resp)
	}
	var v struct {
		Token string `json:"token"`
		Host  string `json:"host"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil || v.Token == "" {
		return pairReply{}, fmt.Errorf("%s : réponse d'association illisible", c.label())
	}
	return pairReply{Token: v.Token, Host: v.Host}, nil
}

// statusError : erreur d'une réponse non 200. Le corps est lu puis fermé.
func (c *Client) statusError(resp *http.Response) error {
	defer resp.Body.Close()
	var body struct {
		Detail string `json:"detail"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body)
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("jeton refusé : refaire --pair sur %s puis --sync wsq://…", c.label())
	case resp.StatusCode == http.StatusConflict && body.Detail == "jeu en cours":
		return ErrBusy
	case body.Detail != "":
		return fmt.Errorf("%s : %s", c.label(), body.Detail)
	}
	return fmt.Errorf("%s : réponse HTTP %d", c.label(), resp.StatusCode)
}

// info : nom de la machine distante (champ host de GET /v1/info).
func (c *Client) Info() (string, error) {
	resp, err := c.Do(http.MethodGet, "/v1/info", nil, nil, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var v struct {
		Host string `json:"host"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil {
		return "", fmt.Errorf("%s : réponse illisible", c.label())
	}
	return v.Host, nil
}

// list : jeux de la machine distante, avec l'état enregistré pour cette machine.
func (c *Client) List() ([]RemoteSave, error) {
	resp, err := c.Do(http.MethodGet, "/v1/saves/list", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var v struct {
		Games []RemoteSave `json:"games"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&v); err != nil {
		return nil, fmt.Errorf("%s : liste illisible", c.label())
	}
	return v.Games, nil
}

// fetch : reçoit les sauvegardes d'une cible (jeu, dossier, jeu Switch) de la machine distante et
// les applique ici. L'archive est d'abord copiée dans un fichier temporaire (TempFile ; sa taille est annoncée :
// une coupure est détectée avant toute modification). L'archivage de la version locale est à la
// charge de l'appelant. Retourne l'empreinte distante.
func (c *Client) Fetch(t Target) (string, error) {
	// L'agent prépare toute l'archive avant de répondre : en-têtes attendus plus longtemps.
	resp, err := c.doWith(c.slow, http.MethodGet, "/v1/saves/tar", url.Values{"game": {t.Name}}, nil, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	fp := resp.Header.Get("X-Wsq-Fingerprint")
	profile := resp.Header.Get("X-Wsq-Profile")
	tmp, err := c.s.TempFile("wsq-recu-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	// Même limite que celle de l'agent pour une archive envoyée : une machine distante ne remplit
	// pas le disque d'ici.
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, c.s.maxBody()+1))
	if err != nil {
		return "", fmt.Errorf("%s : transfert interrompu : %w", c.label(), err)
	}
	if n > c.s.maxBody() {
		return "", fmt.Errorf("%s : archive trop volumineuse (plus de %s)", c.label(), ui.SizeText(c.s.maxBody()))
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := t.Apply(tmp, profile); err != nil {
		return "", fmt.Errorf("archive reçue refusée : %w", err)
	}
	return fp, nil
}

// send : envoie les sauvegardes locales d'une cible à la machine distante, qui remplace les siennes.
// Retourne l'empreinte distante après remplacement et le chemin de l'archive de la version
// distante si elle a été mise de côté ("" sinon).
func (c *Client) Send(t Target) (string, string, error) {
	files := t.Files()
	if len(files) == 0 {
		return "", "", errors.New("rien à envoyer : aucune sauvegarde locale")
	}
	// Empreinte, taille des fichiers et date du plus récent : l'agent les ignore, le manager les garde
	// (état de synchro, et les valeurs qui départagent un conflit, comme dans la liste d'un agent).
	headers := map[string]string{
		"X-Wsq-Fingerprint": t.Fingerprint(files),
		"X-Wsq-Content":     t.Content(files),
		"X-Wsq-Size":        strconv.FormatInt(SaveSize(files), 10),
		"X-Wsq-Newest":      strconv.FormatInt(NewestSave(files), 10),
	}
	if !t.Plain {
		if profs := fileProfiles(files); len(profs) == 1 {
			headers["X-Wsq-Profile"] = profs[0]
		}
	}
	if rel := t.RelDir(); rel != "" {
		headers[DirHeader] = url.PathEscape(rel) // la cible le déclare si elle ne l'a pas
	}
	pr, pw := io.Pipe()
	werrCh := make(chan error, 1)
	go func() {
		_, err := t.WriteArchive(pw, files)
		_ = pw.CloseWithError(err)
		werrCh <- err
	}()
	resp, err := c.Do(http.MethodPut, "/v1/saves/tar", url.Values{"game": {t.Name}}, pr, headers)
	// Libère l'écrivain s'il attend encore la lecture (réponse reçue avant la fin du corps).
	_ = pr.Close()
	if werr := <-werrCh; werr != nil && !errors.Is(werr, io.ErrClosedPipe) {
		return "", "", fmt.Errorf("archive locale : %w", werr)
	}
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var v struct {
		Fingerprint string `json:"fingerprint"`
		Archived    string `json:"archived"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil {
		return "", "", fmt.Errorf("%s : réponse illisible", c.label())
	}
	return v.Fingerprint, v.Archived, nil
}

// ack : confirme à la machine distante l'empreinte commune après une réception.
func (c *Client) Ack(game, fp string) error {
	body, err := json.Marshal(StateRequest{Game: game, Fingerprint: fp})
	if err != nil {
		return fmt.Errorf("encodage de l'état de synchro : %w", err)
	}
	resp, err := c.Do(http.MethodPost, "/v1/saves/state", nil, bytes.NewReader(body),
		map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
