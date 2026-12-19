package steam

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Collection de la bibliothèque Steam où vont les jeux du lanceur. Steam la range en deux endroits, et ce
// code fait de même :
//   - son nom, dans le fichier synchronisé avec le compte (cloud-storage-namespace-1.json). La clé ajoutée à
//     « .modified.json » dit à Steam d'envoyer l'entrée au compte, sinon elle resterait ignorée des autres clients ;
//   - ses jeux non-Steam, propres à la machine, dans localconfig.vdf (WebStorage/user-collections). Mis dans le
//     fichier du compte, ils seraient perdus dès qu'un autre client y change la collection.
// L'étiquette « tags » d'un raccourci ne range rien : Steam ne la lit plus.

const (
	// Collection : nom de la collection, celui qu'utilisait Steam ROM Manager.
	Collection = "WSquash"
	// collectionID : le même sur tous les clients, pour n'avoir qu'une collection par compte.
	collectionID = "wsquashfs"
	cloudPrefix  = "user-collections."
	localKey     = "user-collections"
	localBlock   = "WebStorage"
)

func (u User) cloud(ext string) string {
	return filepath.Join(u.Dir, "config", "cloudstorage", "cloud-storage-namespace-1"+ext)
}
func (u User) localConfig() string { return filepath.Join(u.Dir, "config", "localconfig.vdf") }

// cloudEntry : une entrée du fichier du compte, avec les champs que Steam écrit avant l'envoi.
type cloudEntry struct {
	Key       string `json:"key"`
	Timestamp int64  `json:"timestamp"`
	IsDeleted bool   `json:"is_deleted,omitempty"`
	Value     string `json:"value"`
	Conflict  string `json:"conflictResolutionMethod,omitempty"`
	Method    string `json:"strMethodId,omitempty"`
}

// collectionGames : jeux non-Steam d'une collection sur cette machine.
type collectionGames struct {
	ID      string   `json:"id"`
	Added   []uint32 `json:"added"`
	Removed []uint32 `json:"removed"`
}

// Collect range les raccourcis add dans la collection des jeux du lanceur, créée au besoin, et en sort
// remove. Une collection du même nom déjà faite par l'utilisateur sert telle quelle ; vide, elle n'est pas
// supprimée : elle l'serait sur tous les clients du compte. À n'appeler que Steam fermé. Un fichier de
// forme inconnue est laissé intact.
func (u User) Collect(add, remove []uint32) error {
	if len(add)+len(remove) == 0 {
		return nil
	}
	data, err := os.ReadFile(u.cloud(".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("bibliothèque de Steam jamais ouverte sur ce compte")
	}
	if err != nil {
		return err
	}
	id, entries, err := findCollection(data)
	if err != nil {
		return fmt.Errorf("%s : %w", filepath.Base(u.cloud(".json")), err)
	}
	if id == "" && len(add) == 0 {
		return nil
	}
	var cloud, modified []byte
	if id == "" {
		id = collectionID
		if cloud, err = createCollection(entries); err != nil {
			return err
		}
		if modified, err = u.markModified(cloudPrefix + id); err != nil {
			return err
		}
	}
	if err := u.saveGames(id, add, remove); err != nil || cloud == nil {
		return err
	}
	// La collection en dernier : tant qu'elle manque, le prochain ajout refait tout.
	if err := replaceFile(u.cloud(".modified.json"), modified, 0o644); err != nil {
		return err
	}
	return replaceKept(u.cloud(".json"), cloud)
}

// findCollection : identifiant de la collection du lanceur (renommée ou non), sinon d'une collection du même
// nom, "" sinon ; et toutes les entrées du fichier du compte.
func findCollection(data []byte) (string, [][]json.RawMessage, error) {
	var entries [][]json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return "", nil, err
	}
	found := ""
	for _, pair := range entries {
		var key string
		var e cloudEntry
		if len(pair) != 2 {
			return "", nil, errors.New("forme inconnue")
		}
		if err := errors.Join(json.Unmarshal(pair[0], &key), json.Unmarshal(pair[1], &e)); err != nil {
			return "", nil, err
		}
		id, ok := strings.CutPrefix(key, cloudPrefix)
		if !ok || e.IsDeleted {
			continue
		}
		var c struct {
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(e.Value), &c) != nil || c.Name == "" { // ignorée par Steam aussi
			continue
		}
		if id == collectionID {
			return id, entries, nil
		}
		if found == "" && strings.EqualFold(strings.TrimSpace(c.Name), Collection) {
			found = id
		}
	}
	return found, entries, nil
}

// createCollection : le fichier du compte avec la collection en plus, à la place de celle qui aurait été
// supprimée ; les autres entrées sont recopiées telles quelles.
func createCollection(entries [][]json.RawMessage) ([]byte, error) {
	value, err := compact(map[string]any{"id": collectionID, "name": Collection, "added": []uint32{}, "removed": []uint32{}})
	if err != nil {
		return nil, err
	}
	e := cloudEntry{Key: cloudPrefix + collectionID, Timestamp: time.Now().Unix(), Value: string(value),
		Conflict: "custom", Method: "union-collections"}
	key, err := compact(e.Key)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(entries, func(pair []json.RawMessage) bool { return bytes.Equal(pair[0], key) })
	if at >= 0 {
		var old cloudEntry
		_ = json.Unmarshal(entries[at][1], &old)
		e.Timestamp = max(e.Timestamp, old.Timestamp+1) // Steam garde la plus récente
	}
	body, err := compact(e)
	if err != nil {
		return nil, err
	}
	if at >= 0 {
		entries[at] = []json.RawMessage{key, body}
	} else {
		entries = append(entries, []json.RawMessage{key, body})
	}
	return compact(entries)
}

// markModified : la liste des entrées à envoyer au compte, avec key.
func (u User) markModified(key string) ([]byte, error) {
	keys := []string{}
	data, err := os.ReadFile(u.cloud(".modified.json"))
	if err == nil {
		err = json.Unmarshal(data, &keys)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s : %w", filepath.Base(u.cloud(".modified.json")), err)
	}
	if !slices.Contains(keys, key) {
		keys = append(keys, key)
	}
	return compact(keys)
}

// saveGames ajoute et retire des jeux d'une collection dans localconfig.vdf. Ce fichier porte tous les
// réglages de Steam sur la machine : une seule valeur y est remplacée.
func (u User) saveGames(id string, add, remove []uint32) error {
	fail := func(err error) error { return fmt.Errorf("%s : %w", filepath.Base(u.localConfig()), err) }
	data, err := os.ReadFile(u.localConfig())
	if err != nil {
		return err
	}
	text := string(data)
	value, start, end, err := webStorage(text, localKey)
	if err != nil {
		return fail(err)
	}
	all := map[string]json.RawMessage{}
	if value != "" {
		if err := json.Unmarshal([]byte(value), &all); err != nil {
			return fail(err)
		}
	}
	games := collectionGames{ID: id}
	if raw, ok := all[id]; ok {
		if err := json.Unmarshal(raw, &games); err != nil {
			return fail(err)
		}
	}
	drop := func(list, ids []uint32) []uint32 {
		return slices.DeleteFunc(append([]uint32{}, list...), func(n uint32) bool { return slices.Contains(ids, n) })
	}
	added, removed := drop(games.Added, remove), drop(games.Removed, add)
	for _, n := range add {
		if n != 0 && !slices.Contains(added, n) {
			added = append(added, n)
		}
	}
	if slices.Equal(added, games.Added) && slices.Equal(removed, games.Removed) {
		return nil
	}
	if len(added)+len(removed) == 0 {
		delete(all, id)
	} else if all[id], err = compact(collectionGames{ID: id, Added: added, Removed: removed}); err != nil {
		return err
	}
	out, err := compact(all)
	if err != nil {
		return err
	}
	line := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(string(out)) + `"`
	if start == end {
		line = "\n\t\t\"" + localKey + "\"\t\t" + line
	}
	return replaceKept(u.localConfig(), []byte(text[:start]+line+text[end:]))
}

// webStorage : valeur de name dans le bloc WebStorage de localconfig.vdf, et sa place dans le texte
// (guillemets compris). Absente : start == end, l'endroit où l'écrire.
func webStorage(text, name string) (value string, start, end int, err error) {
	depth, key, keyed, inside, found := 0, "", false, false, false
	for _, tok := range textTokens(text) {
		switch {
		case tok.quoted && (tok.end-tok.start < 2 || text[tok.end-1] != '"'):
			return "", 0, 0, errors.New("fichier tronqué")
		case !tok.quoted && tok.text == "{":
			if depth++; depth == 2 && keyed && strings.EqualFold(key, localBlock) {
				inside = true
				if end == 0 {
					start, end = tok.end, tok.end
				}
			}
			keyed = false
		case !tok.quoted:
			if depth--; depth < 2 {
				inside = false
			}
			keyed = false
		case !keyed:
			key, keyed = tok.text, true
		default:
			if inside && depth == 2 && key == name && !found {
				value, start, end, found = tok.text, tok.start, tok.end, true
			}
			keyed = false
		}
	}
	if depth != 0 || end == 0 {
		return "", 0, 0, errors.New("forme inconnue")
	}
	return value, start, end, nil
}

// compact : JSON sans espace ni échappement de plus, comme Steam l'écrit.
func compact(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
