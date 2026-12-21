package main

// Lecture de l'autorun.cmd et réglages par couches (script bash, section 3).
//
// Du plus faible au plus fort : défauts du lanceur, machine (fichier, puis
// WSQUASHFS_*), dossier (.defaults.autorun), image (autorun.cmd), surcharge
// (<jeu>.wsquashfs.autorun), --set. ENV= se fusionne variable par variable.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Défauts des clés (KEY_DEFAULT) et variables d'environnement machine
// (KEY_ENVVAR) du script.
var keyDefault = map[string]string{
	"DXVK": "1", "VKD3D": "1", "D7VK": "1", "ESYNC": "0", "FSYNC": "0",
	"NVAPI": "auto", "VKREFLEX": "auto", "HIDRAW": "0", "FSR": "0", "FSR4": "0",
	"OPTISCALER": "0", "EXIT_GRACE": "30", "GXVK": "0",
}

var keyEnvVar = map[string]string{
	"DXVK": "WSQUASHFS_DXVK", "D7VK": "WSQUASHFS_D7VK", "NVAPI": "WSQUASHFS_NVAPI",
	"VKREFLEX": "WSQUASHFS_VKREFLEX", "VIRTUAL_DESKTOP": "WSQUASHFS_VIRTUAL_DESKTOP",
	"HIDRAW": "WSQUASHFS_HIDRAW", "FSR": "WSQUASHFS_FSR", "FSR4": "WSQUASHFS_FSR4",
	"OPTISCALER": "WSQUASHFS_OPTISCALER", "EXIT_GRACE": "WSQUASHFS_EXIT_GRACE",
	"GXVK": "WSQUASHFS_GXVK", "FPS_LIMIT": "WSQUASHFS_FPS_LIMIT", "DXVK_HUD": "WSQUASHFS_DXVK_HUD",
	"WAYLAND": "WSQUASHFS_WAYLAND",
}

// layerState : couches de réglages lues (loadLayers) et dernier résultat de layerLookup.
type layerState struct {
	// État des couches lues.
	machineVal map[string]string
	layerVal   map[string]string
	layerSrc   map[string]string
	envVal     map[string]string
	envSrc     map[string]string
	envOrder   []string
	envLayers  int
	envRaw     string

	// Valeur finale et couche qui l'a fournie (LOOKUP_VAL, LOOKUP_SRC).
	lookupVal, lookupSrc string
}

// newLayerState : aucune couche lue.
func newLayerState() layerState {
	return layerState{machineVal: map[string]string{}, layerVal: map[string]string{}, layerSrc: map[string]string{}, envVal: map[string]string{}, envSrc: map[string]string{}}
}

var layers = newLayerState()

var keyLineRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)

// machineLayerFile : ~/.config/wsquashfs/defaults.autorun.
func machineLayerFile() string {
	base := configHome()
	return filepath.Join(base, "wsquashfs/defaults.autorun")
}

// overrideVar : valeur d'une clé d'un fichier de surcharge (ok faux si absente).
func overrideVar(file, key string) (string, bool) {
	if file == "" || !isFile(file) {
		return "", false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	prefix := key + "="
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimRight(strings.TrimPrefix(line, prefix), "\r"), true
		}
	}
	return "", false
}

// overrideKeys : clés présentes dans un fichier, séparées par des espaces.
func overrideKeys(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	var keys []string
	for _, line := range strings.Split(string(data), "\n") {
		if m := keyLineRe.FindStringSubmatch(line); m != nil {
			keys = append(keys, m[1])
		}
	}
	return strings.Join(keys, " ")
}

// splitEnv : découpe une valeur ENV= aux espaces hors guillemets, simples ou
// doubles, comme le shell de Batocera. Les guillemets restent dans le résultat ;
// sans fermeture, un guillemet est un caractère comme un autre.
func splitEnv(raw string) []string {
	var out []string
	start, quote := -1, byte(0)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			if start >= 0 {
				out = append(out, raw[start:i])
				start = -1
			}
			continue
		case (c == '"' || c == '\'') && strings.IndexByte(raw[i+1:], c) >= 0:
			quote = c
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, raw[start:])
	}
	return out
}

// unquoteEnv : valeur sans les guillemets reconnus par splitEnv.
func unquoteEnv(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if c := v[i]; c == '"' || c == '\'' {
			if n := strings.IndexByte(v[i+1:], c); n >= 0 {
				b.WriteString(v[i+1 : i+1+n])
				i += n + 1
				continue
			}
		}
		b.WriteByte(v[i])
	}
	return b.String()
}

// mergeEnvLayer : fusionne une valeur ENV= dans envVal. -NOM retire une
// variable d'une couche plus faible, ENV= vide les retire toutes.
func mergeEnvLayer(src, raw string) {
	layers.envLayers++
	layers.envRaw = raw
	if raw == "" {
		layers.envVal = map[string]string{}
		layers.envSrc = map[string]string{}
		layers.envOrder = nil
		return
	}
	for _, tok := range splitEnv(raw) {
		if strings.HasPrefix(tok, "-") && !strings.Contains(tok, "=") {
			name := tok[1:]
			if name == "" {
				continue
			}
			delete(layers.envVal, name)
			delete(layers.envSrc, name)
			continue
		}
		name := tok
		if i := strings.Index(tok, "="); i >= 0 {
			name = tok[:i]
		}
		if name == "" {
			continue
		}
		if _, seen := layers.envVal[name]; !seen {
			layers.envOrder = append(layers.envOrder, name)
		}
		layers.envVal[name] = tok
		layers.envSrc[name] = src
	}
}

// mergedEnv : ENV= final. Une seule couche avec un ENV= : la ligne telle
// qu'écrite.
func mergedEnv() string {
	if layers.envLayers <= 1 {
		return layers.envRaw
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range layers.envOrder {
		v, ok := layers.envVal[n]
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, v)
	}
	return strings.Join(out, " ")
}

// readLayer : première occurrence de chaque clé d'une couche ; fins de ligne
// DOS tolérées.
func readLayer(src, content string) {
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.ReplaceAll(line, "\r", "")
		m := keyLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key, val := m[1], m[2]
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case key == "ENV":
			mergeEnvLayer(src, val)
		case src == "machine":
			layers.machineVal[key] = val
		default:
			layers.layerVal[key] = val
			layers.layerSrc[key] = src
		}
	}
}

// folderFile : fichier de réglages du dossier de l'image, caché (« .nom ») pour
// ne pas se mêler aux images ; l'ancien nom « _nom », écrit par un manager pas
// encore à jour ou à la main, est lu s'il est seul. Le caché l'emporte.
func folderFile(name string) string {
	dir := filepath.Dir(strings.TrimSuffix(launch.wsquashfsFile, "/"))
	hidden := filepath.Join(dir, "."+name)
	if old := filepath.Join(dir, "_"+name); !isFile(hidden) && isFile(old) {
		return old
	}
	return hidden
}

// loadLayers : lit toutes les couches. image = contenu de l'autorun.cmd de
// l'image ; wsquashfsFile et autorunOverride doivent être posés.
func loadLayers(image string) {
	layers.machineVal = map[string]string{}
	layers.layerVal = map[string]string{}
	layers.layerSrc = map[string]string{}
	layers.envVal = map[string]string{}
	layers.envSrc = map[string]string{}
	layers.envOrder = nil
	layers.envLayers = 0
	layers.envRaw = ""
	launch.machineLayer, launch.folderLayer = "", ""

	if f := machineLayerFile(); isFile(f) {
		launch.machineLayer = f
		data, _ := os.ReadFile(f)
		readLayer("machine", string(data))
	}
	if launch.wsquashfsFile != "" {
		if f := folderFile("defaults.autorun"); isFile(f) {
			launch.folderLayer = f
			data, _ := os.ReadFile(f)
			readLayer("dossier", string(data))
		}
	}
	readLayer("image", image)
	if launch.detectLayer != "" {
		readLayer("détection", launch.detectLayer)
	}
	if launch.autorunOverride != "" && isFile(launch.autorunOverride) {
		data, _ := os.ReadFile(launch.autorunOverride)
		readLayer("surcharge", string(data))
	}
	if len(launch.setArgs) > 0 {
		readLayer("--set", strings.Join(launch.setArgs, "\n"))
	}
}

// layerLookup : valeur finale d'une clé (lookupVal) et sa couche (lookupSrc).
func layerLookup(key, def string) {
	envvar := keyEnvVar[key]
	if v, ok := keyDefault[key]; ok {
		layers.lookupVal = v
	} else {
		layers.lookupVal = def
	}
	layers.lookupSrc = "défaut"
	if v := layers.machineVal[key]; v != "" {
		layers.lookupVal = v
		layers.lookupSrc = "machine"
	}
	if envvar != "" {
		if v := os.Getenv(envvar); v != "" {
			layers.lookupVal = v
			layers.lookupSrc = "machine (" + envvar + ")"
		}
	}
	if src, ok := layers.layerSrc[key]; ok {
		if v := layers.layerVal[key]; v != "" {
			layers.lookupVal = v
			layers.lookupSrc = src
		} else {
			layers.lookupSrc += " (" + src + " : vide)"
		}
	}
	// WSQUASHFS_HIDRAW passe avant tout (choose_hidraw_mode)
	if key == "HIDRAW" {
		if v := os.Getenv("WSQUASHFS_HIDRAW"); v != "" {
			layers.lookupVal = v
			layers.lookupSrc = "machine (WSQUASHFS_HIDRAW, prioritaire)"
		}
	}
}

// autorunVar : valeur finale d'une clé, toutes couches confondues.
func autorunVar(key, def string) string {
	if key == "ENV" {
		return mergedEnv()
	}
	layerLookup(key, def)
	return layers.lookupVal
}

var gameVersionRe = regexp.MustCompile(`(?m)^GAME_VERSION=(.*)$`)

// gameVersion : GAME_VERSION= de l'autorun.cmd (surcharge .autorun d'abord, neighborFile),
// lu dans l'image sans la monter, ou dans un dossier installé.
func gameVersion(path string) string {
	if v, ok := overrideVar(neighborFile(path, ".autorun"), "GAME_VERSION"); ok {
		return unquote(v)
	}
	var content string
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		data, _ := os.ReadFile(strings.TrimSuffix(path, "/") + "/autorun.cmd")
		content = string(data)
	} else {
		content = squashfsCat(path, "autorun.cmd")
	}
	m := gameVersionRe.FindStringSubmatch(content)
	if m == nil {
		return ""
	}
	return unquote(strings.TrimRight(m[1], "\r"))
}
