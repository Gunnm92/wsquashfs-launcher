package main

// Contexte d'un jeu au nom technique au lancement et dans les commandes, numéro Steam lu dans
// l'image, surcharge cherchée chez un voisin de même nom technique (règle de nommage, Task 3).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"wsquashfs-launcher/internal/agent"
	"wsquashfs-launcher/internal/savesync"
)

// gkImage : image squashfs à path, contenant files ; test ignoré sans mksquashfs.
func gkImage(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	mk, err := exec.LookPath("mksquashfs")
	if err != nil {
		t.Skip("mksquashfs absent")
	}
	src := t.TempDir()
	writeTree(t, src, files)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(mk, src, path, "-comp", "gzip", "-noappend", "-quiet", "-no-progress").CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs : %v %s", err, out)
	}
	return path
}

// gkSave : une sauvegarde de partie dans la couche saves/<dir>.
func gkSave(t *testing.T, dir string) {
	t.Helper()
	writeTree(t, filepath.Join(conf.savesDir, dir, "pfx", "drive_c", "users", "steamuser", "Documents"), map[string]string{"s.sav": dir})
}

func TestImageSteamIDSources(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"steam_appid.txt", map[string]string{"bin/steam_appid.txt": "1234\n"}, "1234"},
		{"steam_settings", map[string]string{"steam_settings/steam_appid.txt": "2345"}, "2345"},
		{"steam_api.ini", map[string]string{"bin/steam_api.ini": "[Settings]\r\nAppId=1234\r\n"}, "1234"},
		{"steam_emu.ini, casse", map[string]string{"Bin/STEAM_EMU.INI": "[Settings]\nAppId = 5678\n"}, "5678"},
		{"casse du txt", map[string]string{"Steam_AppID.TXT": "4321"}, "4321"},
		{"480 écarté", map[string]string{"steam_appid.txt": "480"}, ""},
		{"480 écarté, ini", map[string]string{"steam_emu.ini": "AppId=480"}, ""},
		{"non numérique", map[string]string{"steam_appid.txt": "abc"}, ""},
		{"numéros différents", map[string]string{"a/steam_appid.txt": "1", "b/steam_appid.txt": "2"}, ""},
		{"même numéro partout", map[string]string{"a/steam_appid.txt": "7", "b/steam_emu.ini": "AppId=7"}, "7"},
		{"runners ignoré", map[string]string{"runners/GE/steam_appid.txt": "99"}, ""},
		{"drive_c/windows ignoré", map[string]string{"drive_c/windows/system32/steam_appid.txt": "99"}, ""},
		{"prefix empaqueté", map[string]string{"drive_c/Program Files/Jeu/steam_appid.txt": "1234"}, "1234"},
		{"absent", map[string]string{"jeu.exe": "MZ"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, c.files)
			if got := imageSteamID(root); got != c.want {
				t.Errorf("imageSteamID(dossier) = %q ; attendu %q", got, c.want)
			}
			img := gkImage(t, filepath.Join(t.TempDir(), "Jeu.wsquashfs"), c.files)
			if got := imageSteamID(img); got != c.want {
				t.Errorf("imageSteamID(image) = %q ; attendu %q", got, c.want)
			}
		})
	}
}

func TestInitGamePathsUsesTechKey(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	img := gkImage(t, filepath.Join(t.TempDir(), "roms", "win", "split-fiction.wsquashfs"), map[string]string{"jeu.exe": "MZ"})
	gkSave(t, "splitfiction")

	launch.wsquashfsFile = img
	initGamePaths()
	if launch.saveKey != "splitfiction" {
		t.Fatalf("saveKey = %q ; attendu splitfiction", launch.saveKey)
	}
	if launch.gameName != "split-fiction" {
		t.Errorf("gameName = %q : le nom du jeu reste celui du fichier", launch.gameName)
	}
	sv := filepath.Join(conf.savesDir, "splitfiction")
	if launch.savePoint != filepath.Join(sv, "game") || launch.winePoint != filepath.Join(sv, "pfx") {
		t.Errorf("chemins hors de saves/splitfiction : %s, %s", launch.savePoint, launch.winePoint)
	}
	for _, p := range []string{launch.workPoint, launch.squashfsPoint, launch.gamePoint} {
		if filepath.Base(p) != "splitfiction" {
			t.Errorf("chemin hors de la clé : %s", p)
		}
	}

	resolveGameContext()
	if launch.saveKey != "splitfiction" {
		t.Fatalf("saveKey après rattachement = %q", launch.saveKey)
	}
	if !isDirPath(filepath.Join(sv, "pfx", "drive_c", "users")) {
		t.Errorf("sauvegardes de saves/splitfiction perdues")
	}
	id, ok := syncer().LoadIdentity("splitfiction")
	if !ok || id.Name != "split-fiction" || id.System != "win" {
		t.Errorf("identité = %+v, %v", id, ok)
	}
}

// Les notes de ContextKey (conflit de numéro Steam) sont affichées par le lanceur.
func TestResolveGameContextShowsNotes(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	img := gkImage(t, filepath.Join(t.TempDir(), "roms", "win", "Split Fiction.wsquashfs"),
		map[string]string{"jeu.exe": "MZ", "steam_appid.txt": "2"})
	gkSave(t, "splitfiction")
	if err := syncer().SaveIdentity("splitfiction", savesync.Identity{Name: "Split Fiction", AppID: "1"}); err != nil {
		t.Fatal(err)
	}
	launch.wsquashfsFile = img
	initGamePaths()
	out, _ := capteUI(t)
	resolveGameContext()
	if launch.saveKey != "splitfiction2" || !strings.Contains(out.String(), "nouveau contexte splitfiction2") {
		t.Errorf("clé %q, conflit non signalé :\n%s", launch.saveKey, out.String())
	}
}

// Le numéro Steam lu dans l'image rattache un jeu renommé (mots ajoutés) à son contexte, avant le
// montage : tous les chemins suivent la clé finale.
func TestResolveGameContextBySteamID(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	gkSave(t, "splitfiction")
	if err := syncer().SaveIdentity("splitfiction", savesync.Identity{Name: "Split Fiction", AppID: "2001120"}); err != nil {
		t.Fatal(err)
	}
	img := gkImage(t, filepath.Join(t.TempDir(), "roms", "win", "Split Fiction Deluxe.wsquashfs"),
		map[string]string{"jeu.exe": "MZ", "steam_appid.txt": "2001120"})
	launch.wsquashfsFile = img
	initGamePaths()
	if launch.saveKey != "splitfictiondeluxe" {
		t.Fatalf("clé provisoire = %q", launch.saveKey)
	}
	capteUI(t)
	resolveGameContext()
	if launch.saveKey != "splitfiction" || launch.savePoint != savesGameDir("splitfiction") ||
		filepath.Base(launch.gamePoint) != "splitfiction" || filepath.Base(launch.workPoint) != "splitfiction" {
		t.Errorf("rattachement par numéro : clé %q, chemins %s %s %s", launch.saveKey, launch.savePoint, launch.gamePoint, launch.workPoint)
	}
	if launch.lockedGame != "splitfiction" {
		t.Errorf("verrou sur %q ; attendu la clé finale", launch.lockedGame)
	}
	if _, ok := syncer().LoadIdentity("splitfictiondeluxe"); ok {
		t.Errorf("identité créée pour la clé provisoire")
	}
	if launch.lockFile != nil {
		launch.lockFile.Close()
	}
}

func TestSystemPrefixFromRomsPath(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	roms := filepath.Join(t.TempDir(), "roms")
	launch.wsquashfsFile = gkImage(t, filepath.Join(roms, "segaalls", "Blade Strangers (APM3).wsquashfs"), map[string]string{"game.exe": "MZ"})
	initGamePaths()
	if launch.saveKey != "segaallsbladestrangers" {
		t.Errorf("saveKey = %q ; attendu segaallsbladestrangers", launch.saveKey)
	}
	launch.wsquashfsFile = gkImage(t, filepath.Join(roms, "win", "Blade Strangers.wsquashfs"), map[string]string{"game.exe": "MZ"})
	initGamePaths()
	if launch.saveKey != "bladestrangers" {
		t.Errorf("win : saveKey = %q ; attendu bladestrangers", launch.saveKey)
	}
	// Hors d'un dossier roms/<système>/ : aucun préfixe.
	launch.wsquashfsFile = gkImage(t, filepath.Join(t.TempDir(), "Jeux", "Blade Strangers.wsquashfs"), map[string]string{"game.exe": "MZ"})
	initGamePaths()
	if launch.saveKey != "bladestrangers" {
		t.Errorf("hors roms/ : saveKey = %q ; attendu bladestrangers", launch.saveKey)
	}
}

func TestNeighborOverrideByTechName(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "split-fiction.wsquashfs")
	writeTree(t, dir, map[string]string{
		"split-fiction.wsquashfs":         "hsqs",
		"Split Fiction.wsquashfs.autorun": "CMD=a.exe\n",
		"Other.wsquashfs.autorun":         "CMD=b.exe\n",
	})
	capteUI(t)
	if got := neighborFile(img, ".autorun"); got != filepath.Join(dir, "Split Fiction.wsquashfs.autorun") {
		t.Errorf("voisin = %q", got)
	}
	writeTree(t, dir, map[string]string{"Split Fiction (USA).wsquashfs.autorun": "CMD=c.exe\n"})
	out, _ := capteUI(t)
	if got := neighborFile(img, ".autorun"); got != "" {
		t.Errorf("ambigu : %q ; attendu aucun", got)
	}
	if !strings.Contains(out.String(), "Split Fiction (USA).wsquashfs.autorun") {
		t.Errorf("ambiguïté non signalée :\n%s", out.String())
	}
	// Nom exact d'abord, même s'il y a d'autres voisins.
	writeTree(t, dir, map[string]string{"split-fiction.wsquashfs.autorun": "CMD=d.exe\n"})
	if got := neighborFile(img, ".autorun"); got != img+".autorun" {
		t.Errorf("exact : %q", got)
	}
	// Dossier .pc : voisin <dossier>.pc.autorun ; une surcharge d'image ne lui revient pas.
	pc := filepath.Join(dir, "Jeu-Test.pc")
	writeTree(t, dir, map[string]string{"Jeu-Test.pc/autorun.cmd": "", "jeu test.PC.autorun": "CMD=e.exe\n", "Jeu Test.wsquashfs.autorun": ""})
	if got := neighborFile(pc, ".autorun"); got != filepath.Join(dir, "jeu test.PC.autorun") {
		t.Errorf("dossier .pc : %q", got)
	}
	if got := neighborFile(filepath.Join(dir, "absent.wsquashfs"), ".autorun"); got != "" {
		t.Errorf("sans voisin : %q", got)
	}
}

// initGamePaths prend la surcharge du voisin de même nom technique.
func TestInitGamePathsNeighborOverride(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	dir := filepath.Join(t.TempDir(), "roms", "win")
	img := gkImage(t, filepath.Join(dir, "split-fiction.wsquashfs"), map[string]string{"jeu.exe": "MZ"})
	writeTree(t, dir, map[string]string{"Split Fiction.wsquashfs.autorun": "CMD=a.exe\n"})
	launch.wsquashfsFile = img
	initGamePaths()
	if launch.autorunOverride != filepath.Join(dir, "Split Fiction.wsquashfs.autorun") {
		t.Errorf("surcharge = %q", launch.autorunOverride)
	}
}

func TestEraseResolvesDisplayName(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	t.Setenv("WSQUASHFS_BACKUP_DIR", t.TempDir())
	gkSave(t, "splitfiction")
	capteUI(t)
	if rc := cmdErase([]string{"Split Fiction"}); rc != 0 {
		t.Fatalf("--erase : code %d", rc)
	}
	if pathExists(filepath.Join(conf.savesDir, "splitfiction")) {
		t.Errorf("saves/splitfiction non effacé")
	}
	if m, _ := filepath.Glob(filepath.Join(backupDir(), "splitfiction-*.tar.*")); len(m) != 1 {
		t.Errorf("archive au nom de la clé : %v", m)
	}

	// Nom d'affichage enregistré (système hors win) : retrouvé par l'identité.
	gkSave(t, "segaallsbladestrangers")
	if err := syncer().SaveIdentity("segaallsbladestrangers", savesync.Identity{Name: "Blade Strangers (APM3)", System: "segaalls"}); err != nil {
		t.Fatal(err)
	}
	if rc := cmdErase([]string{"Blade Strangers (APM3)"}); rc != 0 {
		t.Fatalf("--erase : code %d", rc)
	}
	if pathExists(filepath.Join(conf.savesDir, "segaallsbladestrangers")) {
		t.Errorf("saves/segaallsbladestrangers non effacé")
	}
}

// TestCommandsSkipEmptyNamesake : le jeu existe aussi installé hors de roms/ (même nom d'affichage,
// sans sauvegarde) : --save, --clear et --erase visent le contexte qui a des sauvegardes.
func TestCommandsSkipEmptyNamesake(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	for _, k := range []string{"arcadegame", "segaallsarcadegame"} {
		if err := syncer().SaveIdentity(k, savesync.Identity{Name: "Arcade Game"}); err != nil {
			t.Fatal(err)
		}
	}
	gkSave(t, "segaallsarcadegame")
	if got := savedKey("Arcade Game"); got != "segaallsarcadegame" {
		t.Errorf("savedKey = %q", got)
	}
	if got, ok := saveTargetsOf([]string{"Arcade Game"}, "--erase"); !ok || len(got) != 1 || got[0] != "segaallsarcadegame" {
		t.Errorf("saveTargetsOf = %v %v", got, ok)
	}
}

// Les verrous d'un jeu se prennent sous sa clé, quel que soit le nom donné (synchro, agent, commandes).
func TestLockIdleGameByKey(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	lock, ok := lockIdleGame("Split Fiction")
	if !ok || lock == nil {
		t.Fatalf("verrou refusé")
	}
	defer lock.Close()
	if !pathExists(lockPath("splitfiction")) || pathExists(lockPath("Split Fiction")) {
		t.Errorf("verrou hors de la clé")
	}
	if _, ok := lockIdleGame("split-fiction"); ok {
		t.Errorf("deux verrous pour le même contexte")
	}
}

// imageKey : deux .images mémorisent la même image (doublon laissé à l'ancien nom) : la clé vivante.
func TestImageKeyPrefersLiveContext(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	img := filepath.Join(t.TempDir(), "roms", "win", "Split Fiction.wsquashfs")
	writeTree(t, filepath.Join(conf.savesDir, ".images"), map[string]string{
		"Split Fiction": img + "\n", // writeTree date les fichiers dans l'ordre : l'un ou l'autre plus récent
		"splitfiction":  img + "\n",
	})
	for _, newer := range []string{"Split Fiction", "splitfiction"} {
		now := time.Now()
		if err := os.Chtimes(filepath.Join(conf.savesDir, ".images", newer), now, now); err != nil {
			t.Fatal(err)
		}
		if got := imageKey(img); got != "splitfiction" {
			t.Errorf("plus récent %q : imageKey = %q ; attendu splitfiction", newer, got)
		}
	}
	// Clé rattachée par le numéro (pas le nom technique de l'image) : son identité la désigne.
	if err := syncer().SaveIdentity("splitfiction", savesync.Identity{Name: "Split Fiction"}); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(img), "Split Fiction Deluxe.wsquashfs")
	writeTree(t, filepath.Join(conf.savesDir, ".images"), map[string]string{"Split Fiction Deluxe": other + "\n"})
	if err := os.WriteFile(filepath.Join(conf.savesDir, ".images", "splitfiction"), []byte(other+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := imageKey(other); got != "splitfiction" {
		t.Errorf("clé par identité : imageKey = %q ; attendu splitfiction", got)
	}
}

// Un dossier à l'ancien nom monté (lancé par un lanceur d'avant la mise à jour) reste occupé.
func TestLockIdleGameChecksGivenName(t *testing.T) {
	keepState(t)
	isolateSaves(t)
	launch.lockedGame = ""
	_ = os.MkdirAll(filepath.Join(conf.cacheDir, "locks"), 0o755)
	f, err := os.Create(lockPath("Split Fiction")) // verrou d'un ancien lanceur, au nom exact
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if lock, ok := lockIdleGame("Split Fiction"); ok {
		if lock != nil {
			lock.Close()
		}
		t.Errorf("jeu en cours sous son ancien nom vu comme arrêté")
	}
}

// Index des roms : préfixe du système seulement sous un dossier roms/, comme au lancement.
func TestRomsIndexPrefixOnlyUnderRoms(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	keepState(t)
	isolateSaves(t)
	romsIndexDone = nil
	t.Cleanup(func() { romsIndexDone = nil })
	jeux := filepath.Join(home, "Jeux")
	roms := filepath.Join(home, "roms")
	writeTree(t, jeux, map[string]string{"segaalls/Blade Strangers.wsquashfs": "hsqs"})
	writeTree(t, roms, map[string]string{"type-x2/Chase.wsquashfs": "hsqs"})
	if err := agentSrv().SaveConfig(agent.Config{Port: 8790, Roms: []string{jeux, roms}}); err != nil {
		t.Fatal(err)
	}
	if got := gameImage("bladestrangers"); got != filepath.Join(jeux, "segaalls", "Blade Strangers.wsquashfs") {
		t.Errorf("hors roms/ : gameImage = %q", got)
	}
	if got := gameImage("typex2chase"); got != filepath.Join(roms, "type-x2", "Chase.wsquashfs") {
		t.Errorf("sous roms/ : gameImage = %q", got)
	}
}

// La surcharge d'une autre image présente (même clé) n'est jamais prise.
func TestNeighborSkipsOtherImagesOverride(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"Jeu (v1.0).wsquashfs":         "hsqs",
		"Jeu (v1.1).wsquashfs":         "hsqs",
		"Jeu (v1.0).wsquashfs.autorun": "CMD=a.exe\n",
		"Autre.pc/autorun.cmd":         "",
		"autre.pc.autorun":             "CMD=b.exe\n",
	})
	capteUI(t)
	if got := neighborFile(filepath.Join(dir, "Jeu (v1.1).wsquashfs"), ".autorun"); got != "" {
		t.Errorf("surcharge de v1.0 prise pour v1.1 : %q", got)
	}
	if got := neighborFile(filepath.Join(dir, "Jeu (v1.0).wsquashfs"), ".autorun"); got != filepath.Join(dir, "Jeu (v1.0).wsquashfs.autorun") {
		t.Errorf("v1.0 : %q", got)
	}
	// Dossier .pc : autre.pc.autorun n'a pas de dossier à lui (Autre.pc diffère par la casse) : pris ;
	// celle de « Autre (USA).pc », présent, ne compte pas.
	if got := neighborFile(filepath.Join(dir, "Autre.pc"), ".autorun"); got != filepath.Join(dir, "autre.pc.autorun") {
		t.Errorf("dossier .pc : %q", got)
	}
	writeTree(t, dir, map[string]string{"Autre (USA).pc/autorun.cmd": "", "Autre (USA).pc.autorun": "CMD=c.exe\n"})
	if got := neighborFile(filepath.Join(dir, "Autre.pc"), ".autorun"); got != filepath.Join(dir, "autre.pc.autorun") {
		t.Errorf("surcharge d'un autre dossier .pc comptée : %q", got)
	}
}
