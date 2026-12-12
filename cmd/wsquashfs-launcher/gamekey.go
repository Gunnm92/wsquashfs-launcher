package main

// Contexte d'un jeu au nom technique (internal/savesync, gamekey.go) : tout ce qui est rangé par jeu
// (saves/<clé>, .work, .images, cacheDir/mnt|wine/<clé>, mise de côté du mode copy, verrou) porte la
// clé du jeu, pas le nom exact de son image : retoucher le nom d'une image ne perd rien. Le nom du
// jeu (launch.gameName) reste celui du fichier : affichage, ludothèque Batocera, sessions.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/ui"
)

// keySyncer : synchro réduite aux dossiers, pour résoudre une clé sans rien d'autre (verrous).
func keySyncer() *savesync.Syncer {
	return savesync.New(savesync.Env{SavesDir: conf.savesDir, CacheDir: conf.cacheDir, CopyUsersStash: copyUsersStash})
}

// gameKey : clé du contexte d'un nom reçu sans image (ligne de commande, agent, synchro) : une clé
// existante, le nom d'affichage enregistré, sinon le nom technique (savesync.KeyOf).
func gameKey(name string) string {
	return keySyncer().KeyOf(name)
}

// gameLockKey : clé sous laquelle un lancement verrouille et monte le jeu d'un nom (savesync.NameKey) :
// un dossier laissé à l'ancien nom ne détourne ni le verrou, ni le démontage, ni l'état « en cours ».
func gameLockKey(name string) string {
	return keySyncer().NameKey(name)
}

// gameSystem : système d'une image ou d'un dossier de jeu, d'après roms/<système>/ ; "" hors d'un
// dossier roms/ (aucun préfixe, comme win).
func gameSystem(p string) string {
	dir := filepath.Dir(strings.TrimSuffix(p, "/"))
	if filepath.Base(filepath.Dir(dir)) != "roms" {
		return ""
	}
	return filepath.Base(dir)
}

// shownName : nom d'affichage d'une clé (dernier nom d'image vu), la clé à défaut. Jamais la clé
// quand un nom est connu.
func shownName(key string) string {
	if id, ok := keySyncer().LoadIdentity(key); ok && id.Name != "" {
		return id.Name
	}
	return key
}

// shownNames : noms d'affichage d'une liste de clés.
func shownNames(keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = shownName(k)
	}
	return out
}

// imageKey : clé du contexte d'une image sans le résoudre (lecture seule, aucun verrou) : parmi les
// .images/<nom> qui mémorisent ce chemin, une clé vivante (fichier d'identité, sinon nom déjà
// technique) plutôt qu'un doublon laissé à l'ancien nom, puis le plus récent ; sinon son nom
// technique.
func imageKey(img string) string {
	img = strings.TrimSuffix(img, "/")
	dir := filepath.Join(conf.savesDir, ".images")
	entries, _ := os.ReadDir(dir)
	ks := keySyncer()
	best, bestRank := "", -1
	var bestTime time.Time
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || recordedImage(e.Name()) != img {
			continue
		}
		k, rank := e.Name(), 0
		if _, ok := ks.LoadIdentity(k); ok {
			rank = 2
		} else if savesync.TechName(k, "") == k {
			rank = 1
		}
		if rank > bestRank || (rank == bestRank && info.ModTime().After(bestTime)) {
			best, bestRank, bestTime = k, rank, info.ModTime()
		}
	}
	if best != "" {
		return best
	}
	return savesync.TechName(savesync.GameNameOf(img), gameSystem(img))
}

// setGamePaths : chemins des montages et sauvegardes du jeu, sous sa clé (launch.saveKey). Le prefix
// n'est jamais dans le dossier du jeu : une image qui ne contient que le jeu a son prefix à part
// (savesDir/<clé>/pfx), comme sous Steam. detectImagePrefix doit avoir été appelé.
func setGamePaths() {
	key := launch.saveKey
	launch.squashfsPoint = filepath.Join(conf.cacheDir, "mnt", key)
	launch.gamePoint = filepath.Join(conf.cacheDir, "wine", key)
	// workdir sur le même système de fichiers que l'upperdir (13/10)
	launch.workPoint = filepath.Join(conf.savesDir, ".work", key)
	if launch.dirMode {
		launch.gamePoint = launch.wsquashfsFile
		launch.squashfsPoint, launch.workPoint = "", ""
	}
	if launch.packagedPrefix {
		launch.winePoint = launch.gamePoint
		launch.savePoint = savesPrefixDir(key)
	} else {
		launch.winePoint = savesPrefixDir(key)
		launch.savePoint = savesGameDir(key)
	}
	if launch.dirMode {
		launch.savePoint = ""
	}
}

// resolveGameContext : rattache le jeu lancé à son contexte (savesync.ContextKey) : numéro Steam lu
// dans l'image sans la monter (ou dans le dossier), anciens dossiers renommés vers la clé. Les notes
// (renommages, doublons laissés, conflit de numéro) vont dans la sortie du lanceur, son journal. Une
// clé finale autre que la provisoire (rattachement par le numéro) : verrou repris sous elle, puis
// tous les chemins recalculés, avant tout montage. Le verrou de la clé provisoire est tenu.
func resolveGameContext() {
	appid := imageSteamID(launch.wsquashfsFile)
	key, notes := syncer().ContextKey(launch.gameName, gameSystem(launch.wsquashfsFile), appid)
	for _, n := range notes {
		ui.Note("Contexte : " + n)
	}
	if key == launch.saveKey {
		return
	}
	held := launch.lockFile
	launch.saveKey = key
	if !acquireGameLock() {
		die(launch.gameName + " est déjà lancé (" + key + ")")
	}
	if held != nil && held != launch.lockFile {
		held.Close()
	}
	ui.KVLine("Contexte", key+" (numéro Steam "+appid+")")
	setGamePaths()
}

// neighborFile : voisin <image><suffix> (surcharge .autorun…) : au nom exact, sinon le seul voisin
// du même dossier, du même type (.wsquashfs ou .pc), dont le nom de jeu a le même nom technique et
// dont l'image (ou le dossier .pc) n'est pas elle-même présente (sinon c'est la surcharge d'une autre
// version, ex. Jeu (v1.0) pour Jeu (v1.1)) :
// renommer l'image seule ne perd pas sa surcharge. Plusieurs candidats : aucun (une mauvaise
// surcharge lancerait le jeu avec les réglages d'un autre), signalé. "" sans voisin.
func neighborFile(image, suffix string) string {
	image = strings.TrimSuffix(image, "/")
	if isFile(image + suffix) {
		return image + suffix
	}
	ext := strings.ToLower(filepath.Ext(image))
	if ext != ".wsquashfs" && ext != ".pc" {
		return ""
	}
	want := savesync.TechName(savesync.GameNameOf(image), "")
	dir := filepath.Dir(image)
	entries, _ := os.ReadDir(dir)
	var found []string
	for _, e := range entries {
		base, ok := strings.CutSuffix(e.Name(), suffix)
		if !ok || strings.ToLower(filepath.Ext(base)) != ext || !isFile(filepath.Join(dir, e.Name())) {
			continue
		}
		if pathExists(filepath.Join(dir, base)) { // surcharge d'une autre image (ou dossier .pc) présente
			continue
		}
		if savesync.TechName(savesync.GameNameOf(base), "") == want {
			found = append(found, e.Name())
		}
	}
	switch len(found) {
	case 0:
		return ""
	case 1:
		return filepath.Join(dir, found[0])
	}
	slices.Sort(found)
	ui.Note("Plusieurs " + suffix + " possibles pour " + filepath.Base(image) + " (" + strings.Join(found, ", ") +
		") : aucun n'est pris, renommer le bon en " + filepath.Base(image) + suffix)
	return ""
}
