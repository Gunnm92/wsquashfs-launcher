package main

// Numéro Steam du jeu : Proton applique des correctifs par jeu (protonfixes,
// réglages internes) d'après ce numéro, que Steam lui donne au lancement.

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"wsquashfs-launcher/internal/imagefs"
)

var (
	steamIDRe    = regexp.MustCompile(`^[1-9][0-9]*$`)
	steamIniIDRe = regexp.MustCompile(`(?im)^[ \t]*appid[ \t]*=[ \t]*([^\s;#]*)`)
)

// steamIDSource : fichier qui donne le numéro Steam (casse du nom ignorée) : steam_appid.txt (Steam,
// et steam_settings/ de l'émulateur Steam), AppId= de steam_api.ini ou steam_emu.ini.
func steamIDSource(name string) bool {
	switch strings.ToLower(name) {
	case "steam_appid.txt", "steam_api.ini", "steam_emu.ini":
		return true
	}
	return false
}

// parseSteamID : numéro donné par le contenu d'un fichier source (nom de base name), "" s'il n'en
// donne pas. 480 est Spacewar, le jeu de test de Steam : il ne désigne aucun jeu.
func parseSteamID(name string, data []byte) string {
	id := strings.TrimSpace(string(data))
	if strings.HasSuffix(strings.ToLower(name), ".ini") {
		m := steamIniIDRe.FindSubmatch(data)
		if m == nil {
			return ""
		}
		id = string(m[1])
	}
	if id == "480" || !steamIDRe.MatchString(id) {
		return ""
	}
	return id
}

// dirSteamID : numéro donné par les fichiers sources du dossier dir (et de dir/steam_settings),
// "" sinon. Le premier qui en donne un l'emporte.
func dirSteamID(dir string) string {
	for _, d := range []string{dir, filepath.Join(dir, "steam_settings")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if !e.IsDir() && steamIDSource(e.Name()) {
				data, _ := os.ReadFile(filepath.Join(d, e.Name()))
				if id := parseSteamID(e.Name(), data); id != "" {
					return id
				}
			}
		}
	}
	return ""
}

// steamIDSkip : dossiers jamais parcourus (chemin relatif à la racine du jeu) : Proton joint
// (runners/) et Windows d'un prefix empaqueté (des milliers de fichiers, aucun jeu).
func steamIDSkip(rel string) bool {
	return rel == "runners" || strings.EqualFold(rel, "drive_c/windows")
}

// imageSteamID : numéro Steam du jeu, cherché partout dans root (dossier du jeu, ou image .wsquashfs
// lue sans la monter, avant tout montage), sauf steamIDSkip, à condition que tous les fichiers
// sources donnent le même ; "" sinon. Seul lecteur du numéro : rattachement du contexte et Proton.
func imageSteamID(root string) string {
	found, agree := "", true
	note := func(name string, data []byte) {
		if id := parseSteamID(name, data); id != "" {
			if found != "" && id != found {
				agree = false
			}
			found = id
		}
	}
	if st, err := os.Stat(root); err == nil && st.Mode().IsRegular() {
		var files []string
		err := imagefs.Walk(root, func(p string, dir bool) bool {
			if dir {
				return !steamIDSkip(p)
			}
			if steamIDSource(path.Base(p)) {
				files = append(files, p)
			}
			return true
		})
		if err != nil {
			return ""
		}
		for _, f := range files {
			data, _ := imageReadFile(root, f)
			note(path.Base(f), data)
		}
	} else {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return nil
			case d.IsDir() && p != root && steamIDSkip(filepath.ToSlash(strings.TrimPrefix(p, root+"/"))):
				return filepath.SkipDir
			case d.IsDir() || !steamIDSource(d.Name()):
				return nil
			}
			data, _ := os.ReadFile(p)
			note(d.Name(), data)
			return nil
		})
	}
	if !agree {
		return ""
	}
	return found
}

// steamAppID : numéro Steam du jeu pour Proton, "" s'il est inconnu. Cherché du dossier de
// l'exécutable à la racine du jeu (steam_settings/ : émulateur Steam), puis partout (imageSteamID).
func steamAppID(game, exe string) string {
	for dir := filepath.Dir(exe); isUnder(dir, game); dir = filepath.Dir(dir) {
		if id := dirSteamID(dir); id != "" {
			return id
		}
	}
	return imageSteamID(game)
}

// umuGameID : GAMEID pour umu-run. protonfixes ne reconnaît un jeu Steam que par
// son numéro seul ; umu, lui, n'annonce ce numéro (SteamAppId) que sous la forme
// umu-<numéro>. Le numéro seul n'est donc donné que si ce Proton a un correctif,
// et que son protonfixes le supporte (voir protonfixesBareIDBroken).
func umuGameID(protonDir, id string) string {
	switch {
	case id == "":
		return "umu-default"
	case isFile(protonDir+"/protonfixes/gamefixes-steam/"+id+".py") && !protonfixesBareIDBroken(protonDir):
		return id
	}
	return "umu-" + id
}

// protonfixesBareIDBroken : protonfixes de ce Proton plante sur un GAMEID sans
// tiret (UMU-Proton 11.0-2e : « split_id[1] if len(split_id) > 0 », IndexError
// avant le lancement, FF VII Rebirth le 21/12). Le jeu passe alors en
// umu-<numéro> : il démarre, sans son correctif propre.
func protonfixesBareIDBroken(protonDir string) bool {
	data, err := os.ReadFile(protonDir + "/protonfixes/fix.py")
	return err == nil && strings.Contains(string(data), "split_id[1] if len(split_id) > 0")
}
