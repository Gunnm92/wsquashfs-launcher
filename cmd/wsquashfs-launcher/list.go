package main

// Commande --list : jeux connus, jeux ayant des sauvegardes et leur état.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/ui"
)

// savedGames : jeux qui ont une couche de sauvegardes.
func savedGames() []string {
	return visibleDirs(conf.savesDir)
}

// visibleDirs : sous-dossiers non cachés de d (glob */ : les noms en point sont
// ignorés, comme .work et .images).
func visibleDirs(d string) []string {
	entries, _ := os.ReadDir(d)
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

// ── --list (13/10) ─────────────────────────────────────────────────────

// knownGames : jeux avec sauvegardes, copie de travail, ou image enregistrée.
func knownGames() []string {
	set := map[string]bool{}
	for _, g := range savedGames() {
		set[g] = true
	}
	for _, g := range visibleDirs(conf.cacheDir + "/wine") {
		set[g] = true
	}
	imgs, _ := os.ReadDir(conf.savesDir + "/.images")
	for _, e := range imgs {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			set[e.Name()] = true
		}
	}
	var out []string
	for g := range set {
		out = append(out, g)
	}
	slices.Sort(out)
	return out
}

// gameHasSaves : le jeu a encore des sauvegardes de partie, au sens de --save, --sync et de la
// suppression par le manager (savesync.CollectSaveFiles : Documents, Saved Games, AppData des profils, caches et
// comptes système exclus), ou des fichiers écrits dans le dossier du jeu (game/ : scores, réglages).
// Le reste de l'overlay (prefix, fichiers temporaires…) ne compte pas.
func gameHasSaves(name string) bool {
	return len(savesync.CollectSaveFiles(syncer().UsersDir(name))) > 0 || hasWrittenFiles(savesGameDir(name))
}

// hasWrittenFiles : la couche haute contient au moins un fichier (marqueurs d'overlay exclus).
func hasWrittenFiles(upper string) bool {
	found := false
	_ = filepath.WalkDir(upper, func(_ string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".wh.") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// imageUnavailable : l'image mémorisée est introuvable et son dossier aussi (absent, vide ou illisible) :
// disque ou partage sans doute non monté, rien ne prouve que le jeu a été retiré.
func imageUnavailable(img string) bool {
	if img == "" || pathExists(img) {
		return false
	}
	entries, err := os.ReadDir(filepath.Dir(img))
	return err != nil || len(entries) == 0
}

// gameState : état d'un jeu (en cours, verrouillé, monté, -).
func gameState(name string) string {
	switch {
	case gameInUse(name):
		return "en cours"
	case gameLocked(name):
		return "verrouillé"
	case isMountPoint(conf.cacheDir + "/wine/" + name):
		return "monté"
	}
	return "-"
}

// cmdList : --list.
func cmdList() {
	games := knownGames()
	if len(games) == 0 {
		ui.StatusLine(ui.Skip, "Aucun jeu connu (aucun lancement enregistré dans "+conf.savesDir+")")
		return
	}
	var rows [][]string
	var orphanEmpty, orphanSaves, unavailable []string
	for _, g := range games {
		version, size, image := "-", "aucune", ""
		img := gameImage(g) // mémorisée, sinon <jeu>.wsquashfs retrouvée dans les roms/
		if img == "" || !pathExists(img) {
			// Image renommée ou retirée : pas de ligne, un rappel en fin de liste (--clean s'il ne
			// reste que l'overlay, réinstaller le jeu s'il reste des sauvegardes)
			switch {
			case gameHasSaves(g):
				orphanSaves = append(orphanSaves, g)
			case imageUnavailable(img):
				unavailable = append(unavailable, g)
			default:
				orphanEmpty = append(orphanEmpty, g)
			}
			continue
		}
		image = img
		version = gameVersion(img)
		if version == "" {
			version = "-"
		}
		if isDirPath(conf.savesDir + "/" + g) {
			size = duHuman(conf.savesDir + "/" + g)
		}
		rows = append(rows, []string{ui.Truncate(shownName(g), ui.NameMax), gameState(g), version, size, image})
	}
	// Taille totale : sur la ligne « Sauvegardes » en fin de liste.
	ui.Title("Jeux connus", ui.Plural(len(rows), "jeu", "jeux"))
	if len(rows) > 0 {
		ui.Table([]string{"Jeu", "État", "Version", "Sauvegardes", "Image"}, rows, []int{3}, ui.StateCell(1, 4))
	}
	ui.Out("")
	ui.KVLine("Sauvegardes", conf.savesDir+" ("+duHuman(conf.savesDir)+" au total)")
	if len(orphanEmpty) > 0 {
		ui.Note(ui.Plural(len(orphanEmpty), "jeu", "jeux") + " sans image ni sauvegarde, non listé(s) : wsquashfs-launcher --clean les retire.")
	}
	if len(unavailable) > 0 {
		ui.Note(ui.Plural(len(unavailable), "jeu", "jeux") + " à l'image inaccessible, non listé(s), gardé(s) (disque non monté ? jeu retiré : --erase) :")
		for _, g := range unavailable {
			ui.Note("  " + shownName(g) + " (" + filepath.Dir(gameImage(g)) + ")")
		}
	}
	if len(orphanSaves) > 0 {
		ui.Note(ui.Plural(len(orphanSaves), "jeu", "jeux") + " sans image mais avec des sauvegardes, non listé(s) : réinstaller le jeu (ou --erase pour tout effacer) :")
		for _, g := range orphanSaves {
			line := "  " + shownName(g)
			if near := nearImages(shownName(g), recordedImage(g)); len(near) > 0 {
				line += " (image proche : " + near[0] + ")"
			}
			ui.Note(line)
		}
	}
}
