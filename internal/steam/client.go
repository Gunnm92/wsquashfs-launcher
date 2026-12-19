package steam

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrAbsent : pas de Steam, ou aucun compte identifiable.
	ErrAbsent = errors.New("aucun Steam sur cette machine")
	// ErrImage : ni PNG ni JPEG.
	ErrImage = errors.New("image refusée : PNG ou JPEG attendu")
)

// Client : le Steam d'un utilisateur. Proc : racine de /proc. Terminate : envoie SIGTERM à un
// processus. Les tests remplacent les deux ensemble : un PID de leur faux /proc ne doit viser personne.
type Client struct {
	Home      string
	Proc      string
	Terminate func(pid int)
}

// User : un compte de ce Steam (dossier userdata/<numéro>).
type User struct{ Dir string }

// root : dossier d'installation de Steam, lien résolu.
func (c Client) root() (string, bool) {
	for _, rel := range []string{".steam/steam", ".steam/root", ".local/share/Steam"} {
		if real, err := filepath.EvalSymlinks(filepath.Join(c.Home, rel)); err == nil {
			if st, err := os.Stat(filepath.Join(real, "userdata")); err == nil && st.IsDir() {
				return real, true
			}
		}
	}
	return "", false
}

// steamID64Base : un numéro de compte est le SteamID64 moins cette base.
const steamID64Base = 76561197960265728

// User : le compte connecté en dernier (loginusers.vdf). Sans cette liste, le seul compte présent.
func (c Client) User() (User, error) {
	root, ok := c.root()
	if !ok {
		return User{}, ErrAbsent
	}
	dirOf := func(account string) (User, bool) {
		dir := filepath.Join(root, "userdata", account)
		st, err := os.Stat(dir)
		return User{Dir: dir}, err == nil && st.IsDir()
	}
	if account := lastAccount(filepath.Join(root, "config", "loginusers.vdf")); account != "" {
		if u, ok := dirOf(account); ok {
			return u, nil
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, "userdata"))
	var accounts []string
	for _, e := range entries {
		if n, err := strconv.ParseUint(e.Name(), 10, 32); err == nil && n != 0 && e.IsDir() {
			accounts = append(accounts, e.Name())
		}
	}
	if len(accounts) == 1 {
		u, _ := dirOf(accounts[0])
		return u, nil
	}
	if len(accounts) == 0 {
		return User{}, fmt.Errorf("%w : aucun compte connecté", ErrAbsent)
	}
	return User{}, fmt.Errorf("%w : plusieurs comptes, dernier connecté inconnu", ErrAbsent)
}

// lastAccount : numéro du compte marqué MostRecent, sinon du plus récemment connecté ; "" si illisible.
func lastAccount(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	best, bestAt := "", int64(-1)
	id, depth, key := "", 0, ""
	for _, tok := range textTokens(string(data)) {
		switch {
		case !tok.quoted && tok.text == "{":
			depth++
			if depth == 2 {
				id = key
			}
			key = ""
		case !tok.quoted && tok.text == "}":
			depth--
			key = ""
		case key == "":
			key = tok.text
		default:
			account := ""
			if n, err := strconv.ParseUint(id, 10, 64); err == nil && n > steamID64Base {
				account = strconv.FormatUint(n-steamID64Base, 10)
			}
			if depth == 2 && account != "" {
				if strings.EqualFold(key, "MostRecent") && tok.text == "1" {
					return account
				}
				if at, err := strconv.ParseInt(tok.text, 10, 64); err == nil && strings.EqualFold(key, "Timestamp") && at > bestAt {
					best, bestAt = account, at
				}
			}
			key = ""
		}
	}
	return best
}

// textToken : un mot, et sa place dans le texte (guillemets compris).
type textToken struct {
	text       string
	quoted     bool
	start, end int
}

// textTokens : mots d'un VDF en texte (chaînes entre guillemets et accolades).
func textTokens(s string) []textToken {
	var out []textToken
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{', '}':
			out = append(out, textToken{text: s[i : i+1], start: i, end: i + 1})
		case '"':
			var b strings.Builder
			start := i
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				b.WriteByte(s[i])
			}
			out = append(out, textToken{text: b.String(), quoted: true, start: start, end: min(i+1, len(s))})
		}
	}
	return out
}

func (u User) shortcuts() string { return filepath.Join(u.Dir, "config", "shortcuts.vdf") }
func (u User) grid() string      { return filepath.Join(u.Dir, "config", "grid") }

// Load : raccourcis du compte ; fichier absent : aucun.
func (u User) Load() (*File, error) {
	data, err := os.ReadFile(u.shortcuts())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return Parse(data)
}

// backupKeep : durée pendant laquelle la copie de sauvegarde n'est pas remplacée, pour garder le fichier
// d'avant une série d'ajouts (chaque jeu écrit le fichier deux fois : le raccourci, puis son icône).
const backupKeep = 10 * time.Minute

const backupExt = ".wsquashfs.bak"

// Save remplace shortcuts.vdf en une fois, après avoir gardé l'ancien. À n'appeler que Steam fermé : il
// garde ses raccourcis en mémoire et réécrirait le fichier.
func (u User) Save(f *File) error {
	data := f.Bytes()
	if _, err := Parse(data); err != nil {
		return err
	}
	return replaceKept(u.shortcuts(), data)
}

// replaceKept remplace un fichier de Steam en une fois, après avoir gardé l'ancien en « .wsquashfs.bak ».
func replaceKept(path string, data []byte) error {
	old, err := os.ReadFile(path)
	mode := fs.FileMode(0o644)
	switch {
	case err == nil:
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		}
		bak := path + backupExt
		if st, err := os.Stat(bak); err != nil || time.Since(st.ModTime()) > backupKeep {
			if err := replaceFile(bak, old, mode); err != nil {
				return fmt.Errorf("copie de sauvegarde impossible : %w", err)
			}
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return replaceFile(path, data, mode)
}

// replaceFile : écriture dans un fichier temporaire du même dossier, puis remplacement.
func replaceFile(path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// artSuffix : nom d'une image dans le dossier grid, après le numéro du raccourci.
var artSuffix = map[string]string{"cover": "p", "banner": "", "hero": "_hero", "logo": "_logo", "icon": "_icon"}

// Kinds : types d'image, dans l'ordre d'affichage.
var Kinds = []string{"cover", "banner", "hero", "logo", "icon"}

// artExt : extensions lues par Steam ou posées par Steam ROM Manager.
var artExt = []string{".png", ".jpg", ".jpeg", ".webp", ".ico", ".tga"}

// logoPosition : position que Steam ROM Manager donne à un logo.
const logoPosition = `{"nVersion":1,"logoPosition":{"pinnedPosition":"BottomLeft","nWidthPct":50,"nHeightPct":50,"nVersion":1}}`

func (u User) artFile(id uint32, kind, ext string) string {
	return filepath.Join(u.grid(), strconv.FormatUint(uint64(id), 10)+artSuffix[kind]+ext)
}

// Art : types d'image présents, par numéro de raccourci (dossier lu une fois).
func (u User) Art() map[uint32][]string {
	found := map[uint32]map[string]bool{}
	entries, _ := os.ReadDir(u.grid())
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if !slices.Contains(artExt, ext) {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), ext)
		digits := stem[:len(stem)-len(strings.TrimLeft(stem, "0123456789"))]
		id, err := strconv.ParseUint(digits, 10, 32)
		if err != nil {
			continue
		}
		for kind, suffix := range artSuffix {
			if stem[len(digits):] == suffix {
				if found[uint32(id)] == nil {
					found[uint32(id)] = map[string]bool{}
				}
				found[uint32(id)][kind] = true
			}
		}
	}
	out := make(map[uint32][]string, len(found))
	for id, kinds := range found {
		for _, kind := range Kinds {
			if kinds[kind] {
				out[id] = append(out[id], kind)
			}
		}
	}
	return out
}

// ArtPath : fichier d'une image, "" si elle manque.
func (u User) ArtPath(id uint32, kind string) string {
	for _, ext := range artExt {
		if st, err := os.Stat(u.artFile(id, kind, ext)); err == nil && st.Mode().IsRegular() {
			return u.artFile(id, kind, ext)
		}
	}
	return ""
}

// PutArt pose une image d'un raccourci (PNG ou JPEG, d'après son contenu) et retire celle d'avant. Steam
// ouvert, elle s'affiche à son prochain démarrage. Retourne son chemin.
func (u User) PutArt(id uint32, kind string, data []byte) (string, error) {
	if !slices.Contains(Kinds, kind) {
		return "", fmt.Errorf("type d'image inconnu : %s", kind)
	}
	ext := ""
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ext = ".png"
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		ext = ".jpg"
	default:
		return "", ErrImage
	}
	path := u.artFile(id, kind, ext)
	if err := replaceFile(path, data, 0o644); err != nil {
		return "", err
	}
	for _, other := range artExt {
		if other != ext {
			if err := removeFile(u.artFile(id, kind, other)); err != nil {
				return "", err
			}
		}
	}
	if kind == "logo" {
		position := u.artFile(id, "banner", ".json")
		if _, err := os.Stat(position); errors.Is(err, fs.ErrNotExist) {
			if err := replaceFile(position, []byte(logoPosition), 0o644); err != nil {
				return "", err
			}
		}
	}
	return path, nil
}

// RemoveArt retire toutes les images d'un raccourci, et la position de son logo.
func (u User) RemoveArt(id uint32) error {
	paths := []string{u.artFile(id, "banner", ".json")}
	for _, kind := range Kinds {
		for _, ext := range artExt {
			paths = append(paths, u.artFile(id, kind, ext))
		}
	}
	for _, p := range paths {
		if err := removeFile(p); err != nil {
			return err
		}
	}
	return nil
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
