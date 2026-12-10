package main

// Numéro Steam du jeu : Proton applique des correctifs par jeu (protonfixes,
// réglages internes) d'après ce numéro, que Steam lui donne au lancement.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var steamIDRe = regexp.MustCompile(`^[1-9][0-9]*$`)

// readSteamID : numéro d'un steam_appid.txt, "" s'il n'en donne pas. 480 est
// Spacewar, le jeu de test de Steam : il ne désigne aucun jeu.
func readSteamID(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	id := strings.TrimSpace(string(data))
	if id == "480" || !steamIDRe.MatchString(id) {
		return ""
	}
	return id
}

// steamAppID : numéro Steam du jeu, "" s'il est inconnu. Cherché du dossier de
// l'exécutable à la racine du jeu (steam_settings/ : émulateur Steam), puis
// partout, à condition que tous les fichiers donnent le même.
func steamAppID(game, exe string) string {
	for dir := filepath.Dir(exe); isUnder(dir, game); dir = filepath.Dir(dir) {
		for _, f := range []string{"steam_appid.txt", "steam_settings/steam_appid.txt"} {
			if id := readSteamID(dir + "/" + f); id != "" {
				return id
			}
		}
	}
	found, errDiffer := "", errors.New("numéros différents")
	err := filepath.WalkDir(game, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case d.IsDir() && p == game+"/runners": // Proton joint à l'image
			return filepath.SkipDir
		case d.IsDir() || !strings.EqualFold(d.Name(), "steam_appid.txt"):
			return nil
		}
		id := readSteamID(p)
		if id != "" && found != "" && id != found {
			return errDiffer
		}
		if id != "" {
			found = id
		}
		return nil
	})
	if err != nil {
		return ""
	}
	return found
}

// umuGameID : GAMEID pour umu-run. protonfixes ne reconnaît un jeu Steam que par
// son numéro seul ; umu, lui, n'annonce ce numéro (SteamAppId) que sous la forme
// umu-<numéro>. Le numéro seul n'est donc donné que si ce Proton a un correctif.
func umuGameID(protonDir, id string) string {
	switch {
	case id == "":
		return "umu-default"
	case isFile(protonDir + "/protonfixes/gamefixes-steam/" + id + ".py"):
		return id
	}
	return "umu-" + id
}
