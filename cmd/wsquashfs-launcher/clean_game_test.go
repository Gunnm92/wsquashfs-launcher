package main

// TASK-056 : --clean <jeu> ne touche que ce jeu, et --clean, --clear et --erase refusent un nom vide,
// invalide ou inconnu (code d'erreur, rien de supprimé).

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"wsquashfs-launcher/internal/savesync"
	"wsquashfs-launcher/internal/ui"
)

// cleanRig : ludothèque jetable où le ménage global a quelque chose à retirer partout : deux jeux avec
// copies de travail et doublon, un jeu orphelin, des archives en trop, un ancien Proton.
type cleanRig struct {
	home, images, backups string
}

func newCleanRig(t *testing.T) cleanRig {
	t.Helper()
	keepState(t)
	isolateSaves(t)
	r := cleanRig{home: t.TempDir(), images: t.TempDir(), backups: t.TempDir()}
	t.Setenv("HOME", r.home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("WSQUASHFS_BACKUP_DIR", r.backups)
	// getfattr factice (aucun attribut) : le paquet attr n'est pas toujours là.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "getfattr"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	r.addGame(t, "splitfiction", "Split Fiction")
	r.addGame(t, "othergame", "Other Game")
	writeTree(t, conf.savesDir, map[string]string{".images/orphan": filepath.Join(r.images, "Orphan.wsquashfs") + "\n"})
	if err := os.MkdirAll(filepath.Join(conf.savesDir, "orphan", "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"01", "02", "03", "04"} {
		writeTree(t, r.backups, map[string]string{"splitfiction-202611" + day + "-100000.tar.zst": "x"})
	}
	for _, v := range []string{"GE-Proton9-1", "GE-Proton10-1"} {
		dir := filepath.Join(r.home, ".local/share/Steam/compatibilitytools.d", v)
		writeTree(t, dir, map[string]string{"proton": "#!/bin/sh\n"})
		if err := os.Chmod(filepath.Join(dir, "proton"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// addGame : jeu installé (<nom>.pc) avec ses copies de travail, un doublon et un fichier à lui.
func (r cleanRig) addGame(t *testing.T, key, name string) {
	t.Helper()
	dir := filepath.Join(r.images, name+".pc")
	writeTree(t, dir, map[string]string{"data.bin": "contenu de l'image"})
	writeTree(t, conf.savesDir, map[string]string{
		key + "/game/data.bin":  "contenu de l'image",
		key + "/game/score.dat": "score",
		".images/" + key:        dir + "\n",
		".work/" + key + "/w":   "w",
	})
	writeTree(t, conf.cacheDir, map[string]string{
		"mnt/" + key + "/m": "m", "wine/" + key + "/c": "c", "work/" + key + "/k": "k",
	})
	if err := syncer().SaveIdentity(key, savesync.Identity{Name: name}); err != nil {
		t.Fatal(err)
	}
}

// files : tout ce que le ménage pourrait toucher (chemin → contenu ; dossiers compris), verrous exclus.
func (r cleanRig) files(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for label, root := range map[string]string{"saves": conf.savesDir, "cache": conf.cacheDir, "home": r.home, "images": r.images, "backups": r.backups} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel := label + strings.TrimPrefix(p, root)
			if rel == "cache/locks" {
				return filepath.SkipDir
			}
			if d.IsDir() {
				out[rel+"/"] = ""
				return nil
			}
			data, err := os.ReadFile(p)
			out[rel] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// removed : chemins disparus entre deux relevés ; un chemin ajouté ou modifié fait échouer le test.
func removed(t *testing.T, before, after map[string]string) []string {
	t.Helper()
	for p, c := range after {
		if old, ok := before[p]; !ok || old != c {
			t.Errorf("ajouté ou modifié : %s", p)
		}
	}
	gone := []string{}
	for _, p := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[p]; !ok {
			gone = append(gone, p)
		}
	}
	return gone
}

// splitFictionCleaned : exactement ce que --clean "Split Fiction" retire.
var splitFictionCleaned = []string{
	"cache/mnt/splitfiction/", "cache/mnt/splitfiction/m",
	"cache/wine/splitfiction/", "cache/wine/splitfiction/c",
	"cache/work/splitfiction/", "cache/work/splitfiction/k",
	"saves/.work/splitfiction/", "saves/.work/splitfiction/w",
	"saves/splitfiction/game/data.bin",
}

func TestCleanOneGameOnly(t *testing.T) {
	for _, form := range []string{"nom", "clé", "image", "dossier .pc", "dossier .pc/", "chemin relatif .pc/"} {
		t.Run(form, func(t *testing.T) {
			r := newCleanRig(t)
			arg := map[string]string{
				"nom": "Split Fiction", "clé": "splitfiction", "image": "/roms/win/Split Fiction.wsquashfs",
				"dossier .pc": r.images + "/Split Fiction.pc", "dossier .pc/": r.images + "/Split Fiction.pc/",
				"chemin relatif .pc/": "Games/Split Fiction.pc/",
			}[form]
			before := r.files(t)
			out, _ := capteUI(t)
			if rc := cmdClean([]string{arg}); rc != 0 {
				t.Fatalf("code %d", rc)
			}
			if got := removed(t, before, r.files(t)); !slices.Equal(got, splitFictionCleaned) {
				t.Errorf("retiré : %q", got)
			}
			if s := out.String(); !strings.Contains(s, "Split Fiction") || !strings.Contains(s, "1 fichier") || strings.Contains(s, "Other Game") {
				t.Errorf("sortie :\n%s", s)
			}
		})
	}
}

// Sans argument : ménage global, les deux jeux et tout le reste (contrôle positif de cleanRig : ce que
// les autres tests disent intact est bien retiré ici).
func TestCleanWithoutGameIsGlobal(t *testing.T) {
	r := newCleanRig(t)
	before := r.files(t)
	capteUI(t)
	if rc := cmdClean(nil); rc != 0 {
		t.Fatalf("code %d", rc)
	}
	got := removed(t, before, r.files(t))
	want := append([]string{
		"cache/wine/othergame/", "saves/othergame/game/data.bin", "saves/orphan/", "saves/.images/orphan",
		"backups/splitfiction-20261101-100000.tar.zst",
		"home/.local/share/Steam/compatibilitytools.d/GE-Proton9-1/",
	}, splitFictionCleaned...)
	for _, p := range want {
		if !slices.Contains(got, p) {
			t.Errorf("non retiré : %s", p)
		}
	}
}

// Un reste de copie de travail sans sauvegarde ni image mémorisée (absent de --list) se nettoie aussi.
func TestCleanGameWithOnlyWorkCopy(t *testing.T) {
	r := newCleanRig(t)
	writeTree(t, conf.cacheDir, map[string]string{"work/lonely/c": "c"})
	before := r.files(t)
	capteUI(t)
	if rc := cmdClean([]string{"Lonely"}); rc != 0 {
		t.Fatalf("code %d", rc)
	}
	if got := removed(t, before, r.files(t)); !slices.Equal(got, []string{"cache/work/lonely/", "cache/work/lonely/c"}) {
		t.Errorf("retiré : %q", got)
	}
}

// Mode copy : drive_c/users de la copie est mis de côté, pas perdu.
func TestCleanOneGameKeepsCopyUsers(t *testing.T) {
	newCleanRig(t)
	writeTree(t, filepath.Join(conf.cacheDir, "wine", "splitfiction"), map[string]string{
		".wsquashfs_cache": "sig", "drive_c/users/u/slot.sav": "partie",
	})
	capteUI(t)
	if rc := cmdClean([]string{"Split Fiction"}); rc != 0 {
		t.Fatalf("code %d", rc)
	}
	if data, _ := os.ReadFile(copyUsersStash("splitfiction") + "/u/slot.sav"); string(data) != "partie" {
		t.Errorf("sauvegarde de la copie perdue : %q", data)
	}
	if pathExists(conf.cacheDir + "/wine/splitfiction") {
		t.Error("copie de travail gardée")
	}
}

// Même nom d'affichage pour deux contextes : le chemin de l'image désigne le bon.
func TestGameArgImagePathPicksItsContext(t *testing.T) {
	r := newCleanRig(t)
	img := filepath.Join(r.images, "roms", "segaalls", "Split Fiction.wsquashfs")
	writeTree(t, conf.savesDir, map[string]string{"segaallssplitfiction/game/s": "s", ".images/segaallssplitfiction": img + "\n"})
	if err := syncer().SaveIdentity("segaallssplitfiction", savesync.Identity{Name: "Split Fiction", System: "segaalls"}); err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{img: "segaallssplitfiction", r.images + "/Split Fiction.pc/": "splitfiction"} {
		if got, ok := saveTargetsOf([]string{arg}, "--erase"); !ok || !slices.Equal(got, []string{want}) {
			t.Errorf("%s : cible = %q %v, attendu %s", arg, got, ok, want)
		}
	}
}

// Jeu en cours (verrou tenu par un lancement) : rien n'est supprimé, ni chez lui ni ailleurs.
func TestCleanBusyGameTouchesNothing(t *testing.T) {
	r := newCleanRig(t)
	writeTree(t, conf.cacheDir, map[string]string{"locks/splitfiction.lock": ""})
	f, err := os.Open(lockPath("splitfiction"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	before := r.files(t)
	_, errs := capteUI(t)
	if rc := cmdClean([]string{"Split Fiction"}); rc == 0 {
		t.Error("code 0 pour un jeu en cours")
	}
	if got := removed(t, before, r.files(t)); len(got) > 0 {
		t.Errorf("retiré : %q", got)
	}
	if s := errs.String(); !strings.Contains(s, "Split Fiction") || !strings.Contains(s, "en cours") {
		t.Errorf("message : %q", s)
	}
}

// Noms refusés par les trois commandes : code d'erreur, message, rien de supprimé. "" , "/" et "."
// désignaient le dossier de toutes les sauvegardes.
func TestGameArgRefused(t *testing.T) {
	cmds := map[string]func([]string) int{"--clean": cmdClean, "--clear": cmdClear, "--erase": cmdErase}
	cases := map[string][]string{
		"vide": {""}, "racine": {"/"}, "point": {"."}, "point/": {"./"}, "deux points": {".."}, "barres": {"//"},
		"extension seule": {".pc"}, "dossier caché": {".images"}, "espace": {" "},
		"inconnu": {"Unknown"}, "chemin inconnu": {"Games/Unknown.pc/"},
		"deux jeux": {"Split Fiction", "Other Game"}, "jeu puis vide": {"Split Fiction", ""},
		"option inconnue": {"--force"}, "option courte": {"-n"},
	}
	for flag, cmd := range cmds {
		for name, args := range cases {
			t.Run(flag+" "+name, func(t *testing.T) {
				r := newCleanRig(t)
				before := r.files(t)
				_, errs := capteUI(t)
				if rc := cmd(args); rc == 0 {
					t.Error("code 0")
				}
				if got := removed(t, before, r.files(t)); len(got) > 0 {
					t.Errorf("retiré : %q", got)
				}
				if errs.Len() == 0 {
					t.Error("aucun message d'erreur")
				}
			})
		}
	}
}

// maintenanceMain transmet le jeu à --clean (cause du ménage global du 27/12) et rend son code.
func TestMaintenancePassesGameToClean(t *testing.T) {
	r := newCleanRig(t)
	before := r.files(t)
	capteUI(t)
	launch.action, launch.cmdArgs = "clean", []string{"Unknown"}
	if rc := maintenanceMain(); rc == 0 {
		t.Error("code 0 pour un jeu inconnu")
	}
	if got := removed(t, before, r.files(t)); len(got) > 0 {
		t.Errorf("retiré : %q", got)
	}
}

// Shaders NVIDIA : --clean <jeu> garde ceux d'un jeu présent (les recalculer coûte des saccades), et
// retire ceux d'un jeu dont l'image a disparu, sauf si son disque n'est sans doute pas monté.
func TestCleanGameShaders(t *testing.T) {
	cases := []struct {
		name string
		gone func(t *testing.T, r cleanRig)
		want bool // shaders gardés
	}{
		{"image présente", func(*testing.T, cleanRig) {}, true},
		{"image disparue", func(t *testing.T, r cleanRig) {
			if err := os.RemoveAll(r.images + "/Split Fiction.pc"); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"disque non monté", func(t *testing.T, r cleanRig) {
			if err := os.RemoveAll(r.images); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newCleanRig(t)
			mine, other := nvidiaGameCache("splitfiction"), nvidiaGameCache("othergame")
			writeTree(t, mine, map[string]string{"GLCache/a/b.bin": "shaders"})
			writeTree(t, other, map[string]string{"GLCache/a/b.bin": "shaders"})
			c.gone(t, r)
			out, _ := capteUI(t)
			if rc := cmdClean([]string{"Split Fiction"}); rc != 0 {
				t.Fatalf("code %d", rc)
			}
			if got := pathExists(mine); got != c.want {
				t.Errorf("shaders gardés : %v, voulu %v", got, c.want)
			}
			if !pathExists(other) {
				t.Error("shaders d'un autre jeu retirés")
			}
			if got := !strings.Contains(out.String(), "Shaders NVIDIA"); got != c.want {
				t.Errorf("sortie :\n%s", out)
			}
		})
	}
}

// Le bilan global dit la taille du cache de shaders, même quand rien n'en est retiré.
func TestCleanReportsShaderCacheSize(t *testing.T) {
	newCleanRig(t)
	writeTree(t, nvidiaGameCache("splitfiction"), map[string]string{"GLCache/a/b.bin": strings.Repeat("x", 3000)})
	out, _ := capteUI(t)
	cmdClean(nil)
	if s := out.String(); !strings.Contains(s, "Cache de shaders NVIDIA") || !strings.Contains(s, ui.SizeText(3000)+" gardés") {
		t.Errorf("sortie :\n%s", s)
	}
}
