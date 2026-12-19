// Package steam : les raccourcis « jeux non-Steam » du client Steam de cette machine (fichier
// shortcuts.vdf du compte), leurs images (dossier grid) et le processus de Steam. Rien ici ne décide
// quand écrire : l'agent (internal/agent/steam.go) n'écrit que Steam fermé.
package steam

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrFormat : shortcuts.vdf illisible ou d'une forme inconnue ; il ne doit pas être réécrit.
var ErrFormat = errors.New("fichier des raccourcis de Steam illisible")

const (
	typeMap    = 0x00
	typeString = 0x01
	typeInt    = 0x02
	typeEnd    = 0x08
	maxDepth   = 16
	rootKey    = "shortcuts"
)

// numberSize : taille des valeurs numériques du format, recopiées sans être interprétées.
var numberSize = map[byte]int{typeInt: 4, 0x03: 4, 0x04: 4, 0x06: 4, 0x07: 8, 0x0A: 8}

// node : un champ du fichier, dans l'ordre du fichier. raw : octets du texte (sans le zéro final) ou du nombre.
type node struct {
	kind     byte
	key      string
	raw      []byte
	children []*node
}

// File : contenu de shortcuts.vdf.
type File struct{ root *node }

// Entry : un raccourci.
type Entry struct{ node *node }

// Shortcut : raccourci à ajouter. Exe et Image : chemins sans guillemets.
type Shortcut struct {
	ID    uint32
	Title string
	Exe   string
	Image string
	Icon  string
}

type parser struct {
	data []byte
	pos  int
}

func (p *parser) byte() (byte, error) {
	if p.pos >= len(p.data) {
		return 0, fmt.Errorf("%w : fichier tronqué", ErrFormat)
	}
	b := p.data[p.pos]
	p.pos++
	return b, nil
}

func (p *parser) text() ([]byte, error) {
	i := bytes.IndexByte(p.data[p.pos:], 0)
	if i < 0 {
		return nil, fmt.Errorf("%w : fichier tronqué", ErrFormat)
	}
	out := bytes.Clone(p.data[p.pos : p.pos+i])
	p.pos += i + 1
	return out, nil
}

// children : champs jusqu'à la marque de fin.
func (p *parser) children(depth int) ([]*node, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("%w : trop de niveaux", ErrFormat)
	}
	var out []*node
	for {
		kind, err := p.byte()
		if err != nil {
			return nil, err
		}
		if kind == typeEnd {
			return out, nil
		}
		key, err := p.text()
		if err != nil {
			return nil, err
		}
		n := &node{kind: kind, key: string(key)}
		size, number := numberSize[kind]
		switch {
		case kind == typeMap:
			n.children, err = p.children(depth + 1)
		case kind == typeString:
			n.raw, err = p.text()
		case number && p.pos+size <= len(p.data):
			n.raw = bytes.Clone(p.data[p.pos : p.pos+size])
			p.pos += size
		case number:
			err = fmt.Errorf("%w : fichier tronqué", ErrFormat)
		default:
			err = fmt.Errorf("%w : champ « %s » de type inconnu (%#x)", ErrFormat, key, kind)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
}

// Parse lit shortcuts.vdf. Vide : aucun raccourci. Un fichier que Bytes ne rendrait pas à l'octet
// près est refusé : le réécrire perdrait quelque chose.
func Parse(data []byte) (*File, error) {
	if len(data) == 0 {
		return &File{root: &node{kind: typeMap, key: rootKey}}, nil
	}
	p := &parser{data: data}
	top, err := p.children(0)
	if err != nil {
		return nil, err
	}
	if len(top) != 1 || top[0].kind != typeMap || !strings.EqualFold(top[0].key, rootKey) {
		return nil, fmt.Errorf("%w : liste « shortcuts » absente", ErrFormat)
	}
	f := &File{root: top[0]}
	for _, n := range f.root.children {
		if n.kind != typeMap {
			return nil, fmt.Errorf("%w : raccourci « %s » inattendu", ErrFormat, n.key)
		}
	}
	if !bytes.Equal(f.Bytes(), data) {
		return nil, fmt.Errorf("%w : il ne serait pas réécrit à l'identique", ErrFormat)
	}
	return f, nil
}

// Bytes : contenu du fichier.
func (f *File) Bytes() []byte { return append(f.root.bytes(), typeEnd) }

func (n *node) bytes() []byte {
	out := append([]byte{n.kind}, n.key...)
	out = append(out, 0)
	if n.kind != typeMap {
		out = append(out, n.raw...)
		if n.kind == typeString {
			out = append(out, 0)
		}
		return out
	}
	for _, c := range n.children {
		out = append(out, c.bytes()...)
	}
	return append(out, typeEnd)
}

// child : champ de ce nom ; Steam ne distingue pas les majuscules (AppName, appname).
func (n *node) child(key string) *node {
	for _, c := range n.children {
		if strings.EqualFold(c.key, key) {
			return c
		}
	}
	return nil
}

func (n *node) string(key string) string {
	if c := n.child(key); c != nil && c.kind == typeString {
		return string(c.raw)
	}
	return ""
}

// setString : écrit un texte, à la place du champ existant ou à la fin. Le zéro termine un texte : il
// est retiré.
func (n *node) setString(key, value string) {
	raw := []byte(strings.ReplaceAll(value, "\x00", ""))
	if c := n.child(key); c != nil && c.kind == typeString {
		c.raw = raw
		return
	}
	n.children = append(n.children, &node{kind: typeString, key: key, raw: raw})
}

func intNode(key string, value uint32) *node {
	return &node{kind: typeInt, key: key, raw: binary.LittleEndian.AppendUint32(nil, value)}
}

// Entries : raccourcis, dans l'ordre du fichier.
func (f *File) Entries() []Entry {
	out := make([]Entry, 0, len(f.root.children))
	for _, n := range f.root.children {
		out = append(out, Entry{node: n})
	}
	return out
}

// Add ajoute un raccourci, avec les champs que Steam écrit lui-même et l'étiquette de Steam ROM Manager.
func (f *File) Add(s Shortcut) Entry {
	str := func(k, v string) *node {
		return &node{kind: typeString, key: k, raw: []byte(strings.ReplaceAll(v, "\x00", ""))}
	}
	n := &node{kind: typeMap, key: strconv.Itoa(len(f.root.children)), children: []*node{
		intNode("appid", s.ID), str("appname", s.Title), str("exe", quoted(s.Exe)), str("StartDir", filepath.Dir(s.Exe)),
		str("icon", s.Icon), str("ShortcutPath", ""), str("LaunchOptions", quoted(s.Image)),
		intNode("IsHidden", 0), intNode("AllowDesktopConfig", 1), intNode("AllowOverlay", 1), intNode("OpenVR", 0),
		intNode("Devkit", 0), str("DevkitGameID", ""), intNode("DevkitOverrideAppID", 0), intNode("LastPlayTime", 0),
		str("FlatpakAppID", ""), str("sortas", ""),
		{kind: typeMap, key: "tags", children: []*node{str("0", "WSquash")}},
	}}
	f.root.children = append(f.root.children, n)
	f.renumber()
	return Entry{node: n}
}

// Remove retire un raccourci ; les suivants sont renumérotés, comme le fait Steam.
func (f *File) Remove(e Entry) {
	kept := f.root.children[:0:0]
	for _, n := range f.root.children {
		if n != e.node {
			kept = append(kept, n)
		}
	}
	f.root.children = kept
	f.renumber()
}

func (f *File) renumber() {
	for i, n := range f.root.children {
		n.key = strconv.Itoa(i)
	}
}

// ID : numéro du raccourci (nomme aussi ses images), 0 s'il n'en a pas.
func (e Entry) ID() uint32 {
	if c := e.node.child("appid"); c != nil && c.kind == typeInt {
		return binary.LittleEndian.Uint32(c.raw)
	}
	return 0
}

// Title : nom affiché par Steam.
func (e Entry) Title() string { return e.node.string("appname") }

// SetTitle change le nom affiché ; le numéro ne change pas.
func (e Entry) SetTitle(title string) { e.node.setString("appname", title) }

// Icon : chemin de l'icône.
func (e Entry) Icon() string { return e.node.string("icon") }

// SetIcon change le chemin de l'icône.
func (e Entry) SetIcon(path string) { e.node.setString("icon", path) }

// Image : image ou dossier de jeu ouvert par ce raccourci si son programme est le lanceur (nom de
// fichier launcher), "" sinon.
func (e Entry) Image(launcher string) string {
	exe := splitArgs(e.node.string("exe"))
	if len(exe) == 0 || filepath.Base(exe[0]) != launcher {
		return ""
	}
	for _, a := range append(exe[1:], splitArgs(e.node.string("LaunchOptions"))...) {
		if filepath.IsAbs(a) && (strings.HasSuffix(a, ".wsquashfs") || strings.HasSuffix(a, ".pc")) {
			return filepath.Clean(a)
		}
	}
	return ""
}

// SetImage change le fichier ouvert, sans toucher aux autres arguments.
func (e Entry) SetImage(path string) {
	old := e.Image(filepath.Base(firstArg(e.node.string("exe"))))
	for _, key := range []string{"LaunchOptions", "exe"} {
		value := e.node.string(key)
		for _, form := range []string{quoted(old), "'" + old + "'", strings.ReplaceAll(old, " ", `\ `), old} {
			if old != "" && strings.Contains(value, form) {
				e.node.setString(key, strings.Replace(value, form, quoted(path), 1))
				return
			}
		}
	}
	e.node.setString("LaunchOptions", quoted(path))
}

func firstArg(s string) string {
	if args := splitArgs(s); len(args) > 0 {
		return args[0]
	}
	return ""
}

func quoted(s string) string { return `"` + s + `"` }

// splitArgs : découpe une ligne de commande (guillemets simples et doubles, barre oblique inverse).
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out
}

// AppID : numéro que Steam ROM Manager donne à un raccourci (exe sans guillemets). Le garder retrouve
// les réglages et les images d'un jeu retiré puis remis.
func AppID(exe, title string) uint32 {
	return crc32.ChecksumIEEE([]byte(quoted(exe)+title)) | 0x80000000
}

// FreeID : AppID, ou un autre numéro stable s'il est déjà pris par un raccourci ou dans taken.
func (f *File) FreeID(exe, title, image string, taken map[uint32]bool) uint32 {
	taken = maps.Clone(taken)
	if taken == nil {
		taken = map[uint32]bool{}
	}
	for _, e := range f.Entries() {
		taken[e.ID()] = true
	}
	id := AppID(exe, title)
	for seed := image; taken[id]; seed += "+" {
		id = AppID(exe, title+seed)
	}
	return id
}
