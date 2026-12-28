package main

// Commandes --clean (copies de travail, doublons, jeux sans image ni sauvegarde ; ou un seul jeu), --clear (ne garde
// que drive_c/users) et --erase (archive, puis efface les sauvegardes d'un jeu).

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/ui"
)

// ── --clean (01/10) ────────────────────────────────────────────────────

// underOpaque : vrai si rel est sous un dossier opaque (le fichier de
// l'upperdir est alors le seul visible).
func underOpaque(upper, rel string) bool {
	d := rel
	for strings.Contains(d, "/") {
		d = d[:strings.LastIndex(d, "/")]
		if _, ok := launch.opaqueCache[d]; !ok {
			launch.opaqueCache[d] = "n"
			if isFile(upper+"/"+d+"/.wh..wh..opq") || hasOpaqueXattr(upper+"/"+d) {
				launch.opaqueCache[d] = "y"
			}
		}
		if launch.opaqueCache[d] == "y" {
			return true
		}
	}
	return false
}

// hasOpaqueXattr : attribut opaque fuse-overlayfs ou noyau à "y".
func hasOpaqueXattr(p string) bool {
	out, err := exec.Command("getfattr", "-d", "-m", `^user\.(fuseoverlayfs|overlay)\.opaque$`, p).Output()
	return err == nil && strings.Contains(string(out), `="y"`)
}

// hasWineXattr : attributs Wine (DOS, sécurité) présents.
func hasWineXattr(p string) bool {
	out, err := exec.Command("getfattr", "-d", "-m", `^user\.(wine|DOSATTRIB)`, p).Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// cleanResult : ce que --clean a fait des sauvegardes d'un jeu.
type cleanResult struct {
	skip  string // raison pour laquelle les doublons n'ont pas été cherchés
	n     int    // doublons retirés
	bytes int64  // place libérée
}

// cleanSaves : --clean pour un jeu. Ménage sans risque : ne retire des
// sauvegardes que les doublons certains (fichiers identiques à l'image, DLL
// que Proton recopie à chaque lancement). Tout ce que le jeu a écrit reste.
func cleanSaves(name string) cleanResult {
	lock, idle := lockIdleGame(name)
	if !idle {
		return cleanResult{skip: skipBusy}
	}
	if lock != nil {
		defer lock.Close()
	}
	return dedupSaves(name)
}

// dedupSaves : cleanSaves, verrou du jeu tenu par l'appelant.
func dedupSaves(name string) cleanResult {
	// Couche haute de l'overlay : game/ (jeu seul), sinon pfx/ (image qui contient le prefix).
	upper := savesGameDir(name)
	if !isDirPath(upper) {
		upper = savesPrefixDir(name)
	}
	skip, n, freed := removeDuplicates(name, upper, savesPrefixDir(name))
	return cleanResult{skip, n, freed}
}

// Raisons de cleanResult.skip.
const (
	skipBusy    = "en cours"
	skipNoImage = "image inconnue"
)

// usersAside : drive_c/users mis de côté pendant --clear.
func usersAside(saves string) string { return saves + "/.users" }

// restoreUsersAside : remet en place drive_c/users laissé de côté par un --clear
// interrompu. Erreur, et rien de modifié, si des sauvegardes ont été écrites
// depuis : les deux dossiers sont gardés, à trier à la main.
func restoreUsersAside(saves string) error {
	users, aside := saves+"/pfx/drive_c/users", usersAside(saves)
	if !isDirPath(aside) {
		return nil
	}
	_ = os.Remove(users) // dossier vide seulement
	if pathExists(users) {
		return errors.New("deux dossiers de sauvegardes, " + aside + " (--clear interrompu) et " + users + " : garder le bon")
	}
	if err := os.MkdirAll(filepath.Dir(users), 0o755); err != nil {
		return err
	}
	return os.Rename(aside, users)
}

// keepOnlyUsers : ne laisse dans les sauvegardes d'un jeu (savesDir/<jeu>)
// que pfx/drive_c/users. Faux s'il ne reste rien (dossier supprimé). Erreur si
// les sauvegardes ne peuvent pas être mises de côté (rien n'est retiré) ou
// remises en place (elles restent dans .users).
func keepOnlyUsers(saves string) (bool, error) {
	if err := restoreUsersAside(saves); err != nil {
		return true, err
	}
	users, kept := saves+"/pfx/drive_c/users", usersAside(saves)
	if isDirPath(users) {
		if err := os.Rename(users, kept); err != nil {
			return true, err
		}
	}
	entries, _ := os.ReadDir(saves)
	for _, e := range entries {
		if e.Name() != ".users" {
			_ = os.RemoveAll(saves + "/" + e.Name())
		}
	}
	if err := restoreUsersAside(saves); err != nil {
		return true, err
	}
	_ = os.Remove(saves)
	return isDirPath(saves), nil
}

// removeDuplicates : retire de la couche haute (saves) les fichiers identiques
// à l'image du jeu (copiés sans être modifiés), puis du prefix les DLL que
// Proton recopie.
func removeDuplicates(name, saves, prefix string) (skip string, n int, bytesFreed int64) {
	img := ""
	if data, err := os.ReadFile(conf.savesDir + "/.images/" + name); err == nil {
		img = strings.TrimRight(string(data), "\n")
	}
	switch {
	case img == "" || !pathExists(img):
		skip = skipNoImage
	case !cmdOK("getfattr", "--version"):
		skip = "getfattr absent (paquet attr)"
	default:
		_ = os.MkdirAll(conf.cacheDir, 0o755)
		mnt, err := os.MkdirTemp(conf.cacheDir, "purge.")
		if err != nil {
			return
		}
		root := mnt
		isDirImg := false
		if st, err := os.Stat(img); err == nil && st.IsDir() {
			root = img
			isDirImg = true
		}
		if isDirImg || mountSquashfs(img, mnt) {
			if !isDirImg {
				// Interrompu (signal) : cleanup démonte l'image au lieu de la laisser montée.
				purgeMount.Store(&mnt)
			}
			launch.opaqueCache = map[string]string{}
			_ = filepath.Walk(saves, func(f string, info os.FileInfo, err error) error {
				if err != nil || !info.Mode().IsRegular() {
					return nil
				}
				rel := strings.TrimPrefix(f, saves+"/")
				if strings.HasPrefix(filepath.Base(rel), ".wh.") {
					return nil
				}
				lower := root + "/" + rel
				lst, err := os.Lstat(lower)
				if err != nil || !lst.Mode().IsRegular() {
					return nil
				}
				if info.Size() != lst.Size() || underOpaque(saves, rel) || hasWineXattr(f) {
					return nil
				}
				if !sameContent(f, lower) {
					return nil
				}
				if os.Remove(f) == nil {
					n++
					bytesFreed += info.Size()
				}
				return nil
			})
			if !isDirImg {
				umountRetry(mnt)
				purgeMount.Store(nil)
			}
		} else {
			skip = "montage de l'image impossible"
		}
		_ = os.Remove(mnt)
	}
	// Prefix Proton : DXVK, vkd3d-proton et nvapi recopiés à chaque lancement.
	if cfg, err := os.ReadFile(prefix + "/config_info"); err == nil {
		lines := strings.Split(string(cfg), "\n")
		if len(lines) >= 3 {
			lib := strings.TrimRight(lines[2], "\r")
			if lib != "" && isDirPath(lib+"wine") {
				dirs := []string{prefix + "/drive_c/windows/system32", prefix + "/drive_c/windows/syswow64"}
				for _, d := range dirs {
					entries, _ := os.ReadDir(d)
					for _, e := range entries {
						if !e.Type().IsRegular() {
							continue
						}
						f := d + "/" + e.Name()
						for _, comp := range []string{"dxvk", "vkd3d-proton", "nvapi"} {
							for _, arch := range []string{"x86_64", "i386"} {
								c := lib + "wine/" + comp + "/" + arch + "-windows/" + e.Name()
								if isFile(c) && sameContent(f, c) {
									if info, err := os.Stat(f); err == nil && os.Remove(f) == nil {
										n++
										bytesFreed += info.Size()
									}
									goto next
								}
							}
						}
					next:
					}
				}
			}
		}
	}
	return skip, n, bytesFreed
}

// sameContent : deux fichiers identiques octet par octet (cmp -s).
func sameContent(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	for {
		ba := make([]byte, 64*1024)
		bb := make([]byte, 64*1024)
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if errors.Is(ea, io.EOF) || errors.Is(ea, io.ErrUnexpectedEOF) {
			return errors.Is(eb, io.EOF) || errors.Is(eb, io.ErrUnexpectedEOF)
		}
		if ea != nil || eb != nil {
			return false
		}
	}
}

// workDirs : copies de travail d'un jeu (clé key), présentes ou non.
func workDirs(key string) []string {
	return []string{conf.cacheDir + "/mnt/" + key, conf.cacheDir + "/wine/" + key, conf.savesDir + "/.work/" + key, conf.cacheDir + "/work/" + key}
}

// removeWorkDir : supprime une copie de travail (un des workDirs d'un jeu arrêté et non monté, verrou
// tenu par l'appelant). Faux, et copie gardée, si ses sauvegardes de partie n'ont pas pu être mises de
// côté (mode copy : elles sont dans la copie).
func removeWorkDir(d string) (freed int64, ok bool) {
	g := filepath.Base(d)
	if filepath.Dir(d) == conf.cacheDir+"/wine" && !stashCopyUsers(d, g) {
		ui.Warn(g + " : sauvegardes de la copie de travail impossibles à mettre de côté, copie gardée")
		return 0, false
	}
	freed = filesSize(d)
	_ = os.RemoveAll(d)
	return freed, true
}

// cleanCache : copies de travail (mnt, wine, work) des jeux qui ne tournent pas.
// Retourne la place libérée (fichiers des copies supprimées).
func cleanCache() (freed int64) {
	unmountAllStale()
	dirs, _ := filepath.Glob(conf.cacheDir + "/mnt/*")
	more, _ := filepath.Glob(conf.cacheDir + "/wine/*")
	dirs = append(dirs, more...)
	more, _ = filepath.Glob(conf.savesDir + "/.work/*")
	dirs = append(dirs, more...)
	more, _ = filepath.Glob(conf.cacheDir + "/work/*")
	dirs = append(dirs, more...)
	for _, d := range dirs {
		if _, err := os.Lstat(d); err != nil {
			continue
		}
		g := filepath.Base(d)
		lock, idle := lockIdleGame(g)
		if !idle || isMountPoint(conf.cacheDir+"/mnt/"+g) {
			if lock != nil {
				lock.Close()
			}
			continue
		}
		n, _ := removeWorkDir(d)
		freed += n
		if lock != nil {
			lock.Close()
		}
	}
	freed += syncer().PruneTemp()
	ui.StatusLine(ui.OK, "Copies de travail supprimées")
	return freed
}

// pruneOldProtons : --clean (18/11) — anciennes versions de GE-Proton,
// UMU-Proton et proton-cachyos (20/11, dossiers proton-cachyos-* seulement :
// pas les Proton dérivés comme DenuvOwO-cachyos) installées par --setup
// (~/.local/share/Steam/compatibilitytools.d),
// la plus récente de chaque famille gardée. fams : familles à traiter seulement
// (--setup ge-proton retire les anciens GE-Proton après une installation) ;
// aucune : toutes. Un Proton en cours d'utilisation
// (chemin dans la ligne de commande ou l'environnement d'un processus) est
// gardé. Les prefixes créés par une version retirée passent à la plus récente
// de la famille (findProtonRunner). Proton du système, de Steam ou de Heroic :
// jamais touchés.
func pruneOldProtons(fams ...string) (removed []string, freed int64) {
	dir := filepath.Join(os.Getenv("HOME"), ".local/share/Steam/compatibilitytools.d")
	entries, _ := filepath.Glob(dir + "/*")
	newest := map[string]string{}
	var candidates []string
	for _, d := range entries {
		if st, err := os.Lstat(d); err != nil || !st.IsDir() || !isExecutable(d+"/proton") {
			continue
		}
		fam := protonFamilyOf(filepath.Base(d))
		if fam == "proton-cachyos" && !strings.HasPrefix(strings.ToLower(filepath.Base(d)), "proton-cachyos-") {
			continue
		}
		if fam != "GE-Proton" && fam != "UMU-Proton" && fam != "proton-cachyos" {
			continue
		}
		if len(fams) > 0 && !slices.Contains(fams, fam) {
			continue
		}
		candidates = append(candidates, d)
		if cur := newest[fam]; cur == "" || versionLess(filepath.Base(cur), filepath.Base(d)) {
			newest[fam] = d
		}
	}
	for _, d := range candidates {
		if newest[protonFamilyOf(filepath.Base(d))] == d || protonInUse(d) {
			continue
		}
		size := filesSize(d)
		if os.RemoveAll(d) == nil {
			removed = append(removed, filepath.Base(d))
			freed += size
		}
	}
	return removed, freed
}

// protonInUse : un processus utilise ce Proton (chemin dans sa ligne de
// commande ou son environnement, PROTONPATH compris).
func protonInUse(d string) bool {
	needle := []byte(d + "/")
	procs, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range procs {
		for _, f := range []string{"/cmdline", "/environ"} {
			data, err := os.ReadFile(p + f)
			if err == nil && (bytes.Contains(data, needle) || bytes.Contains(data, []byte(d+"\x00"))) {
				return true
			}
		}
	}
	return false
}

// filesSize : taille des fichiers ordinaires d'un dossier.
func filesSize(dir string) (total int64) {
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// cmdClean : --clean [jeu]. Sans jeu : ménage de toute la ludothèque ; un jeu nommé : lui seul.
func cmdClean(args []string) int {
	if len(args) > 0 {
		return cleanGame(args)
	}
	cleanAll()
	return 0
}

// cleanGame : --clean <jeu> : copies de travail et doublons de ce jeu, rien de global (ni archives, ni
// jeux orphelins, ni anciens Proton, ni shaders des autres jeux). Jeu en cours ou monté : rien n'est touché.
func cleanGame(args []string) int {
	key, name, ok := gameArg(args, "--clean", func(key string) bool {
		return slices.Contains(knownGames(), key) || slices.ContainsFunc(workDirs(key), isDirPath)
	})
	if !ok {
		return 1
	}
	if key == "" {
		return fail("jeu inconnu : " + name + " (rien n'a été supprimé ; jeux connus : --list)")
	}
	shown := shownName(key)
	lock, idle := lockIdleGame(key)
	if lock != nil {
		defer lock.Close()
	}
	if !idle || isMountPoint(conf.cacheDir+"/mnt/"+key) {
		return fail(shown + " est en cours ou monté : rien n'a été supprimé (quitter le jeu, ou --umount)")
	}
	ui.Title("Nettoyage", shown)
	rc, copies := 0, int64(0)
	for _, d := range workDirs(key) {
		if !isDirPath(d) {
			continue
		}
		n, ok := removeWorkDir(d)
		copies += n
		if !ok {
			rc = 1
		}
	}
	r := dedupSaves(key)
	dups := "aucun à retirer"
	switch {
	case r.n > 0:
		dups = ui.Plural(r.n, "fichier", "fichiers") + ", " + ui.SizeText(r.bytes) + " libérés"
	case r.skip == skipNoImage:
		dups = "non cherchés : image inconnue (lancer le jeu une fois)"
	case r.skip != "":
		dups = "non cherchés : " + r.skip
	}
	pairs := []ui.Pair{{"Copie de travail", ui.SizeText(copies) + " libérés"}, {"Doublons", dups}}
	// Shaders : gardés tant que le jeu est là (les recalculer coûte des saccades).
	var shaders int64
	img, cache := gameImage(key), nvidiaGameCache(key)
	if img != "" && !pathExists(img) && !imageUnavailable(img) && isDirPath(cache) {
		shaders = filesSize(cache)
		_ = os.RemoveAll(cache)
		pairs = append(pairs, ui.Pair{"Shaders NVIDIA", ui.SizeText(shaders) + " libérés (image disparue)"})
	}
	ui.KV(2, pairs...)
	if rc != 0 {
		ui.Verdict(false, "Nettoyage incomplet : copie de travail gardée")
		return rc
	}
	ui.Verdict(true, "Nettoyage terminé : "+ui.SizeText(copies+r.bytes+shaders)+" libérés")
	return 0
}

// cleanAll : --clean sans jeu. Ménage sans risque : copies de travail, doublons
// certains des sauvegardes, archives les plus anciennes de --erase. Les jeux
// sont regroupés par rubrique : doublons retirés (tableau), puis bilan.
func cleanAll() {
	ui.Title("Nettoyage", "copies de travail et doublons des sauvegardes")
	cacheFreed := cleanCache()
	archives, archivesFreed := pruneBackups()
	orphans := pruneOrphanSaves()
	protons, protonsFreed := pruneOldProtons()
	shaders, shadersFreed := pruneNvidiaCache(nvidiaCacheDir(), nvidiaCacheMax, nvidiaCacheKeep)

	games := savedGames()
	var busy, noImage, failed []string
	var rows [][]string
	cleaned, untouched, files := 0, 0, 0
	var freed int64
	for _, g := range games {
		shown := shownName(g)
		switch r := cleanSaves(g); {
		case r.skip == skipBusy:
			busy = append(busy, shown)
		case r.skip == skipNoImage:
			noImage = append(noImage, shown)
		case r.skip != "" && r.n == 0:
			failed = append(failed, shown+" : "+r.skip)
		case r.n == 0:
			untouched++
		default:
			rows = append(rows, []string{ui.Truncate(shown, ui.NameMax), strconv.Itoa(r.n), ui.SizeText(r.bytes)})
			cleaned++
			files += r.n
			freed += r.bytes
		}
	}
	if cleaned > 0 {
		ui.Section("Doublons retirés")
		var total ui.Cell
		if cleaned > 1 {
			rows = append(rows, []string{"Total", strconv.Itoa(files), ui.SizeText(freed)})
			total = ui.BoldRow(len(rows) - 1)
		}
		ui.Table([]string{"Jeu", "Fichiers", "Libéré"}, rows, []int{1, 2}, total)
	}
	ui.List("En cours ou montés, ignorés", busy)
	ui.List("Image inconnue, doublons non cherchés (lancer le jeu une fois)", noImage)
	ui.List("Doublons non cherchés", failed)
	ui.List("Sans image ni sauvegarde, retirés", shownNames(orphans))
	ui.List("Anciennes versions de Proton retirées (la plus récente est gardée)", protons)

	ui.Section("Bilan")
	placeLibre := cacheFreed + archivesFreed + freed + protonsFreed + shadersFreed
	bilan := []ui.Pair{{"Copies de travail", ui.SizeText(cacheFreed) + " libérés"}}
	if archives > 0 {
		bilan = append(bilan, ui.Pair{"Archives", ui.Plural(archives, "supprimée", "supprimées") + ", " + ui.SizeText(archivesFreed) + " libérés"})
	}
	if cleaned > 0 {
		bilan = append(bilan, ui.Pair{"Doublons", ui.Plural(files, "fichier", "fichiers") + " dans " + ui.Plural(cleaned, "jeu", "jeux") + ", " + ui.SizeText(freed) + " libérés"})
	} else {
		bilan = append(bilan, ui.Pair{"Doublons", "aucun à retirer"})
	}
	if untouched > 0 {
		bilan = append(bilan, ui.Pair{"Sans doublon", ui.Plural(untouched, "jeu", "jeux")})
	}
	if len(orphans) > 0 {
		bilan = append(bilan, ui.Pair{"Sans image ni sauvegarde", ui.Plural(len(orphans), "jeu retiré", "jeux retirés")})
	}
	if len(protons) > 0 {
		bilan = append(bilan, ui.Pair{"Proton", ui.Plural(len(protons), "ancienne version retirée", "anciennes versions retirées") + ", " + ui.SizeText(protonsFreed) + " libérés"})
	}
	if left := filesSize(nvidiaCacheDir()); shaders > 0 || left > 0 {
		text := ui.SizeText(left) + " gardés"
		if shaders > 0 {
			text = ui.Plural(shaders, "ancien jeu retiré", "anciens jeux retirés") + ", " + ui.SizeText(shadersFreed) + " libérés, " + ui.SizeText(left) + " gardés"
		}
		bilan = append(bilan, ui.Pair{"Cache de shaders NVIDIA", text})
	}

	if skipped := len(busy) + len(noImage) + len(failed); skipped > 0 {
		bilan = append(bilan, ui.Pair{"Non traités", ui.Plural(skipped, "jeu", "jeux") + " (voir ci-dessus)"})
	}
	bilan = append(bilan,
		ui.Pair{"Place libérée", ui.SizeText(placeLibre)},
		ui.Pair{"Sauvegardes", conf.savesDir + " (" + duHuman(conf.savesDir) + " au total)"})
	ui.KV(2, bilan...)
	ui.Verdict(true, "Nettoyage terminé : "+ui.SizeText(placeLibre)+" libérés")
}

// ── --clear (01/10) et --erase (12/11) ─────────────────────────────────

// clearSaves : --clear pour un jeu (clé key). Ne garde que drive_c/users (les
// sauvegardes de partie) : prefix, registre et fichiers écrits ailleurs sont
// retirés et recréés au lancement suivant.
func clearSaves(key string, g ui.Games) {
	saves := conf.savesDir + "/" + key
	name := shownName(key)
	lock, idle := lockIdleGame(key)
	if !idle {
		g.Line(ui.Skip, name, "monté ou en cours, ignoré")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	kept, err := keepOnlyUsers(saves)
	switch {
	case err != nil:
		g.Line(ui.Fail, name, "sauvegardes non réduites ("+err.Error()+")")
	case kept:
		g.Line(ui.OK, name, "gardé "+duHuman(saves)+" (drive_c/users)")
	default:
		g.Line(ui.OK, name, "rien à garder, supprimé")
	}
}

// eraseSaves : --erase pour un jeu (clé key). Archive drive_c/users (archive au nom de la clé),
// puis supprime toute la couche de sauvegardes : le jeu repart de son image. Rien n'est
// supprimé si l'archive échoue.
func eraseSaves(key string, g ui.Games) {
	saves := conf.savesDir + "/" + key
	name := shownName(key)
	lock, idle := lockIdleGame(key)
	if !idle {
		g.Line(ui.Skip, name, "monté ou en cours, ignoré")
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	if err := restoreUsersAside(saves); err != nil {
		g.Line(ui.Fail, name, "sauvegardes gardées ("+err.Error()+")")
		return
	}
	// Mode copy : cleanCache vient de mettre drive_c/users de côté.
	stash := copyUsersStash(key)
	parent, member := "", ""
	switch {
	case isDirPath(saves + "/pfx/drive_c/users"):
		parent, member = saves+"/pfx", "drive_c/users"
	case isDirPath(stash):
		parent, member = filepath.Dir(stash), key
	}
	archive := ""
	if parent != "" {
		var err error
		if archive, err = archiveUsers(key, parent, member); err != nil {
			g.Line(ui.Fail, name, "archive impossible ("+err.Error()+"), sauvegardes gardées")
			return
		}
	}
	forgetGameSaves(key)
	if archive != "" {
		g.Line(ui.OK, name, "supprimé, archive : "+filepath.Base(archive)+" ("+duHuman(archive)+")")
	} else {
		g.Line(ui.OK, name, "supprimé (pas de drive_c/users à archiver)")
	}
}

// forgetGameSaves : --erase : efface tout l'overlay d'un jeu (couche de sauvegardes, mise de côté du
// mode copy) et son chemin d'image mémorisé : il repart de son image et --list ne le montre plus.
// Le jeu doit être arrêté (verrou tenu par l'appelant).
func forgetGameSaves(name string) {
	_ = os.RemoveAll(filepath.Join(conf.savesDir, name))
	_ = os.RemoveAll(copyUsersStash(name))
	_ = os.Remove(filepath.Join(conf.savesDir, ".images", name))
}

// gameArg : jeu nommé par --clean, --clear ou --erase (flag) : son nom (d'image ou d'affichage), sa clé,
// son image ou son dossier .pc, avec ou sans « / » final. ok faux, message affiché, pour un argument en
// trop, une option ou un nom refusé par ValidGame : vide, « / », « . » ou « .. » désigneraient le
// dossier de toutes les sauvegardes. key vide : aucun jeu que known reconnaît (name : le nom compris).
func gameArg(args []string, flag string, known func(key string) bool) (key, name string, ok bool) {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		ui.Usage(os.Args[0] + " " + flag + " [jeu] (un seul jeu, nom entre guillemets)")
		return "", "", false
	}
	name = savesync.GameNameOf(args[0])
	if !savesync.ValidGame(name) {
		msg := "nom de jeu invalide : « " + args[0] + " »"
		if args[0] == "" {
			msg = "nom de jeu vide"
		}
		ui.Error(msg + " (rien n'a été supprimé)")
		return "", "", false
	}
	has := func(k string) bool { return savesync.ValidGame(k) && known(k) }
	// Un chemin désigne son propre contexte, pas un homonyme d'un autre système.
	if strings.Contains(args[0], "/") {
		if p, err := filepath.Abs(args[0]); err == nil && has(imageKey(p)) {
			return imageKey(p), name, true
		}
	}
	if key = keySyncer().KeyAmong(name, has); has(key) {
		return key, name, true
	}
	return "", name, true
}

// saveTargetsOf : clés des jeux visés par --clear ou --erase (flag) : un seul, ou tous. ok faux,
// message affiché, si l'argument est refusé (gameArg) ou si le jeu n'a pas de sauvegarde.
func saveTargetsOf(args []string, flag string) ([]string, bool) {
	if len(args) == 0 {
		return savedGames(), true
	}
	key, name, ok := gameArg(args, flag, func(key string) bool {
		return isDirPath(conf.savesDir+"/"+key) || isDirPath(copyUsersStash(key))
	})
	if !ok {
		return nil, false
	}
	if key == "" {
		ui.Error("aucune sauvegarde pour " + name)
		return nil, false
	}
	return []string{key}, true
}

// cmdClear : --clear [jeu].
func cmdClear(args []string) int {
	targets, ok := saveTargetsOf(args, "--clear")
	if !ok {
		return 1
	}
	ui.Title("Sauvegardes réduites à drive_c/users", ui.Plural(len(targets), "jeu", "jeux"))
	ui.Note("Scores et réglages enregistrés ailleurs (jeux arcade, dossier du jeu,",
		"registre) seront perdus. Aucune archive n'est faite (tout effacer, avec",
		"archive : --erase).")
	if isTerminal() && !confirm("Continuer ?") {
		ui.StatusLine(ui.Skip, "Abandon : rien n'a été modifié")
		return 1
	}
	ui.Out("")
	cleanCache()
	g := ui.NewGames(shownNames(targets))
	for _, key := range targets {
		clearSaves(key, g)
	}
	return 0
}

// cmdErase : --erase [jeu].
func cmdErase(args []string) int {
	targets, ok := saveTargetsOf(args, "--erase")
	if !ok {
		return 1
	}
	ui.Title("Effacement des sauvegardes", ui.Plural(len(targets), "jeu", "jeux"))
	ui.Note("Chaque jeu repart de son image. drive_c/users est archivé avant dans", backupDir())
	ui.Note("Restauration :")
	ui.Code("tar -xf <archive> -C " + conf.savesDir + "/<jeu>/pfx/")
	if isTerminal() && !confirm("Continuer ?") {
		ui.StatusLine(ui.Skip, "Abandon : rien n'a été modifié")
		return 1
	}
	ui.Out("")
	cleanCache()
	g := ui.NewGames(shownNames(targets))
	for _, key := range targets {
		eraseSaves(key, g)
	}
	return 0
}

// pruneOrphanSaves : --clean : jeux sans image (renommée ou retirée, introuvable aussi dans les roms/)
// qui n'ont plus de sauvegarde (gameHasSaves faux) : il ne reste que leur overlay (prefix, fichiers
// temporaires), inutile sans image. Image peut-être sur un disque non monté (imageUnavailable) : gardé ; leur dossier et leur chemin mémorisé sont retirés. Jeux en cours
// ou montés : ignorés. Retourne les jeux retirés.
func pruneOrphanSaves() []string {
	var out []string
	for _, g := range knownGames() {
		if img := gameImage(g); (img != "" && pathExists(img)) || imageUnavailable(img) || gameHasSaves(g) {
			continue
		}
		lock, ok := lockIdleGame(g)
		if !ok {
			continue
		}
		if os.RemoveAll(filepath.Join(conf.savesDir, g)) == nil {
			_ = os.Remove(filepath.Join(conf.savesDir, ".images", g))
			out = append(out, g)
		}
		if lock != nil {
			lock.Close()
		}
	}
	return out
}
