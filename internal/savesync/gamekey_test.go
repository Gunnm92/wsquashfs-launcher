package savesync

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// gkPutSave : une sauvegarde du périmètre dans la couche saves/<dir>, datée de mtime (secondes Unix).
func gkPutSave(t *testing.T, s *Syncer, dir string, mtime int64) {
	t.Helper()
	p := filepath.Join(s.env.SavesDir, dir, "pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav")
	syncTestPut(t, p, dir, time.Unix(mtime, 0))
}

// gkPut : fichier quelconque sous root.
func gkPut(t *testing.T, root, rel, content string) {
	t.Helper()
	syncTestPut(t, filepath.Join(root, filepath.FromSlash(rel)), content, syncTestTime)
}

func gkExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// gkHasNote : une note contient tous les morceaux donnés.
func gkHasNote(notes []string, parts ...string) bool {
	for _, n := range notes {
		ok := true
		for _, p := range parts {
			if !strings.Contains(n, p) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestContextKeyMigratesOldExactDir(t *testing.T) {
	backups := t.TempDir()
	s := New(Env{CacheDir: t.TempDir(), SavesDir: t.TempDir(), BackupDir: func() string { return backups }})
	saves := s.env.SavesDir
	gkPutSave(t, s, "Split Fiction", 100)
	gkPut(t, saves, ".images/Split Fiction", "/roms/win/Split Fiction.wsquashfs")
	gkPut(t, saves, ".work/Split Fiction/work/x", "w")
	gkPut(t, saves, ".sync/m/Split Fiction.json", `{"fingerprint":"abc"}`)
	gkPut(t, s.env.CacheDir, "wine/Split Fiction/system.reg", "reg")
	gkPut(t, s.env.CacheDir, "copy-users/Split Fiction/steamuser/x", "u")
	gkPut(t, backups, "Split Fiction-20250102-030405.tar.zst", "bk")
	gkPut(t, backups, "Other-20250102-030405.tar.zst", "autre")

	key, notes := s.ContextKey("split-fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q, attendu splitfiction", key)
	}
	for _, p := range []string{
		filepath.Join(saves, "splitfiction", "pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav"),
		filepath.Join(saves, ".images", "splitfiction"),
		filepath.Join(saves, ".work", "splitfiction", "work", "x"),
		filepath.Join(saves, ".sync", "m", "splitfiction.json"),
		filepath.Join(s.env.CacheDir, "wine", "splitfiction", "system.reg"),
		filepath.Join(s.env.CacheDir, "copy-users", "splitfiction", "steamuser", "x"),
		filepath.Join(backups, "splitfiction-20250102-030405.tar.zst"),
		filepath.Join(backups, "Other-20250102-030405.tar.zst"),
	} {
		if !gkExists(p) {
			t.Errorf("absent après migration : %s", p)
		}
	}
	for _, p := range []string{
		filepath.Join(saves, "Split Fiction"),
		filepath.Join(saves, ".images", "Split Fiction"),
		filepath.Join(saves, ".work", "Split Fiction"),
		filepath.Join(saves, ".sync", "m", "Split Fiction.json"),
		filepath.Join(s.env.CacheDir, "wine", "Split Fiction"),
		filepath.Join(s.env.CacheDir, "copy-users", "Split Fiction"),
		filepath.Join(backups, "Split Fiction-20250102-030405.tar.zst"),
	} {
		if gkExists(p) {
			t.Errorf("ancien nom resté : %s", p)
		}
	}
	id, ok := s.LoadIdentity("splitfiction")
	if !ok || id != (Identity{Name: "split-fiction", System: "win"}) {
		t.Errorf("identité %+v (%v)", id, ok)
	}
	if !gkHasNote(notes, "Split Fiction → splitfiction") {
		t.Errorf("notes %q : renommage non signalé", notes)
	}
	// Relancé : rien à faire, rien à signaler.
	if key2, notes2 := s.ContextKey("split-fiction", "win", ""); key2 != key || len(notes2) != 0 {
		t.Errorf("second appel : %q %q", key2, notes2)
	}
}

func TestContextKeyResumesInterruptedMigration(t *testing.T) {
	s := testSyncer(t)
	saves := s.env.SavesDir
	gkPutSave(t, s, "splitfiction", 100)
	gkPut(t, saves, ".images/Split Fiction", "/roms/win/Split Fiction.wsquashfs")
	gkPut(t, saves, ".sync/m/Split Fiction.json", `{"fingerprint":"abc"}`)

	key, _ := s.ContextKey("Split Fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q", key)
	}
	if data, err := os.ReadFile(filepath.Join(saves, ".images", "splitfiction")); err != nil || string(data) != "/roms/win/Split Fiction.wsquashfs" {
		t.Errorf(".images non terminé : %q %v", data, err)
	}
	if !gkExists(filepath.Join(saves, ".sync", "m", "splitfiction.json")) || gkExists(filepath.Join(saves, ".sync", "m", "Split Fiction.json")) {
		t.Error("état de synchro non terminé")
	}
	if !gkExists(filepath.Join(saves, "splitfiction", "pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav")) {
		t.Error("sauvegarde perdue")
	}

	// Les deux côtés existent : rien n'est écrasé, le reste est laissé et signalé.
	gkPut(t, saves, ".images/Split Fiction", "ancien")
	_, notes := s.ContextKey("Split Fiction", "win", "")
	if data, _ := os.ReadFile(filepath.Join(saves, ".images", "Split Fiction")); string(data) != "ancien" {
		t.Error("reste effacé")
	}
	if data, _ := os.ReadFile(filepath.Join(saves, ".images", "splitfiction")); string(data) != "/roms/win/Split Fiction.wsquashfs" {
		t.Error("cible écrasée")
	}
	if !gkHasNote(notes, ".images/Split Fiction") {
		t.Errorf("notes %q : reste non signalé", notes)
	}
}

func TestContextKeyAppIDFirst(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("oldname", Identity{Name: "Old Name", AppID: "123"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "oldname", 100)
	key, _ := s.ContextKey("New Name", "win", "123")
	if key != "oldname" {
		t.Fatalf("clé %q, attendu oldname", key)
	}
	if id, _ := s.LoadIdentity("oldname"); id.Name != "New Name" || id.AppID != "123" {
		t.Errorf("identité %+v", id)
	}
	if gkExists(filepath.Join(s.env.SavesDir, ".games", "newname.json")) {
		t.Error("contexte newname créé")
	}
}

func TestContextKeyAppIDConflict(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("splitfiction", Identity{Name: "Split Fiction", AppID: "1"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "splitfiction", 100)
	key, notes := s.ContextKey("Split Fiction", "win", "2")
	if key != "splitfiction2" {
		t.Fatalf("clé %q, attendu splitfiction2", key)
	}
	if !gkHasNote(notes, "numéro Steam 2", "splitfiction (1)", "splitfiction2") {
		t.Errorf("notes %q : conflit non signalé", notes)
	}
	if id, _ := s.LoadIdentity("splitfiction"); id.AppID != "1" {
		t.Errorf("contexte d'origine modifié : %+v", id)
	}
	if id, _ := s.LoadIdentity("splitfiction2"); id.AppID != "2" || id.Name != "Split Fiction" {
		t.Errorf("nouveau contexte : %+v", id)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "splitfiction", "pfx")) {
		t.Error("sauvegardes de l'autre jeu déplacées")
	}
	// Ensuite le numéro suffit : plus de conflit à signaler.
	if key2, notes2 := s.ContextKey("Split Fiction", "win", "2"); key2 != "splitfiction2" || len(notes2) != 0 {
		t.Errorf("second appel : %q %q", key2, notes2)
	}
}

// gkDuplicateFixture : Split Fiction (newest 100) et split-fiction (newest 200).
func gkDuplicateFixture(t *testing.T) *Syncer {
	s := testSyncer(t)
	gkPutSave(t, s, "Split Fiction", 100)
	gkPutSave(t, s, "split-fiction", 200)
	gkPut(t, s.env.SavesDir, ".images/Split Fiction", "a")
	gkPut(t, s.env.SavesDir, ".images/split-fiction", "b")
	return s
}

func TestContextKeyDuplicateKeepsNewest(t *testing.T) {
	s := gkDuplicateFixture(t)
	saves := s.env.SavesDir
	key, notes := s.ContextKey("Split Fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q", key)
	}
	save := filepath.Join("pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav")
	if data, _ := os.ReadFile(filepath.Join(saves, "splitfiction", save)); string(data) != "split-fiction" {
		t.Errorf("clé = %q, attendu le contenu de split-fiction", data)
	}
	if data, _ := os.ReadFile(filepath.Join(saves, ".images", "splitfiction")); string(data) != "b" {
		t.Errorf(".images de la clé = %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(saves, "Split Fiction", save)); string(data) != "Split Fiction" {
		t.Error("le plus ancien n'est pas resté en place")
	}
	if !gkExists(filepath.Join(saves, ".images", "Split Fiction")) {
		t.Error(".images du plus ancien déplacé")
	}
	if !gkHasNote(notes, "doublon laissé : saves/Split Fiction", "splitfiction") {
		t.Errorf("notes %q : doublon non signalé", notes)
	}
}

func TestContextKeyOrderIndependent(t *testing.T) {
	a, b := gkDuplicateFixture(t), gkDuplicateFixture(t)
	ka, _ := a.ContextKey("Split Fiction", "win", "")
	kb, _ := b.ContextKey("split-fiction", "win", "")
	if ka != kb {
		t.Fatalf("clés %q / %q", ka, kb)
	}
	tree := func(s *Syncer) map[string]string {
		m := syncTestTree(t, s.env.SavesDir)
		for k := range m {
			if strings.HasPrefix(k, ".games") {
				delete(m, k)
			}
		}
		return m
	}
	if ta, tb := tree(a), tree(b); !reflect.DeepEqual(ta, tb) {
		t.Errorf("résultats différents :\n%v\n%v", ta, tb)
	}

}

// TestContextKeyKeepsKeyInUse : saves/<clé> existe (plus ancien) et un ancien nom a des sauvegardes plus
// récentes : la clé n'est pas renommée, l'ancien dossier reste intact, c'est signalé.
func TestContextKeyKeepsKeyInUse(t *testing.T) {
	s := testSyncer(t)
	saves := s.env.SavesDir
	gkPutSave(t, s, "splitfiction", 100)
	gkPutSave(t, s, "Split Fiction", 200)
	gkPut(t, saves, ".images/Split Fiction", "a")
	before := syncTestTree(t, filepath.Join(saves, "Split Fiction"))
	key, notes := s.ContextKey("Split Fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q", key)
	}
	save := filepath.Join("pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav")
	if data, _ := os.ReadFile(filepath.Join(saves, "splitfiction", save)); string(data) != "splitfiction" {
		t.Errorf("clé modifiée : %q", data)
	}
	if after := syncTestTree(t, filepath.Join(saves, "Split Fiction")); !reflect.DeepEqual(before, after) {
		t.Errorf("ancien dossier modifié :\n%v\n%v", before, after)
	}
	if !gkExists(filepath.Join(saves, ".images", "Split Fiction")) || gkExists(filepath.Join(saves, ".images", "splitfiction")) {
		t.Error(".images du doublon déplacé")
	}
	entries, _ := os.ReadDir(saves)
	for _, e := range entries {
		if strings.Contains(e.Name(), "ancien") {
			t.Errorf("dossier mis de côté : %s", e.Name())
		}
	}
	if !gkHasNote(notes, "doublon laissé : saves/Split Fiction", "splitfiction") {
		t.Errorf("notes %q : doublon non signalé", notes)
	}
}

// TestContextKeySavelessKeepsDataOutOfKey : la clé n'existe que comme copie de travail (mode copy)
// avec des sauvegardes ; un ancien nom sans sauvegarde a une couche saves/<ancien>. La couche ne
// passe pas sous la clé (elle masquerait la copie) ; seuls .images et l'état suivent.
func TestContextKeySavelessKeepsDataOutOfKey(t *testing.T) {
	s := testSyncer(t)
	saves, cache := s.env.SavesDir, s.env.CacheDir
	gkPut(t, cache, "wine/splitfiction/.wsquashfs_cache", "sig")
	syncTestPut(t, filepath.Join(cache, "wine", "splitfiction", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav"), "copie", time.Unix(100, 0))
	gkPut(t, saves, "Split Fiction/pfx/drive_c/users/steamuser/AppData/Local/Temp/x.tmp", "tmp")
	gkPut(t, saves, ".images/Split Fiction", "a")
	gkPut(t, saves, ".sync/m/Split Fiction.json", `{"fingerprint":"abc"}`)

	key, notes := s.ContextKey("Split Fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q", key)
	}
	if got, want := s.UsersDir(key), filepath.Join(cache, "wine", "splitfiction", "drive_c", "users"); got != want {
		t.Errorf("UsersDir = %q, attendu %q", got, want)
	}
	if _, ok := s.newestOf(key); !ok {
		t.Error("sauvegardes de la clé masquées")
	}
	if gkExists(filepath.Join(saves, "splitfiction")) || !gkExists(filepath.Join(saves, "Split Fiction", "pfx")) {
		t.Error("couche de l'ancien nom passée sous la clé")
	}
	if !gkExists(filepath.Join(saves, ".images", "splitfiction")) || !gkExists(filepath.Join(saves, ".sync", "m", "splitfiction.json")) {
		t.Error(".images ou état non migré")
	}
	if !gkHasNote(notes, "laissé : saves/Split Fiction", "splitfiction") {
		t.Errorf("notes %q : couche laissée non signalée", notes)
	}
}

func TestKeyOfReceivedNames(t *testing.T) {
	s := testSyncer(t)
	if got := s.KeyOf("Split Fiction"); got != "splitfiction" {
		t.Errorf("KeyOf(Split Fiction) = %q", got)
	}
	gkPutSave(t, s, "splitfiction", 100)
	if got := s.KeyOf("splitfiction"); got != "splitfiction" {
		t.Errorf("KeyOf(splitfiction) = %q", got)
	}
	// Le contexte dont l'identité porte ce nom, même si sa clé vient d'un numéro Steam.
	if err := s.SaveIdentity("oldname", Identity{Name: "New Name", AppID: "123"}); err != nil {
		t.Fatal(err)
	}
	if got := s.KeyOf("New Name"); got != "oldname" {
		t.Errorf("KeyOf(New Name) = %q", got)
	}
	for _, n := range []string{"dossier:Notes", "switch:0100ABCD"} {
		if got := s.KeyOf(n); got != n {
			t.Errorf("KeyOf(%q) = %q", n, got)
		}
	}
}

// TestKeyOfServesOldFolder : un contexte pas encore migré (saves/<ancien nom>, copie de travail ou
// mise de côté) est servi sous son nom ; NameKey donne toujours la clé de rattachement (verrou).
func TestKeyOfServesOldFolder(t *testing.T) {
	for _, where := range []string{"saves", "wine", "stash"} {
		s := testSyncer(t)
		switch where {
		case "saves":
			gkPutSave(t, s, "Split Fiction", 100)
		case "wine":
			gkPut(t, s.env.CacheDir, "wine/Split Fiction/system.reg", "reg")
		case "stash":
			gkPut(t, filepath.Dir(s.copyUsersStash("Split Fiction")), "Split Fiction/steamuser/x", "u")
		}
		if got := s.KeyOf("Split Fiction"); got != "Split Fiction" {
			t.Errorf("%s : KeyOf = %q, attendu le dossier existant", where, got)
		}
		if got := s.NameKey("Split Fiction"); got != "splitfiction" {
			t.Errorf("%s : NameKey = %q", where, got)
		}
	}
}

// gkSaveOf : contenu de la sauvegarde posée par gkPutSave dans saves/<dir> ("" si absente).
func gkSaveOf(s *Syncer, dir string) string {
	data, _ := os.ReadFile(filepath.Join(s.env.SavesDir, dir, "pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav"))
	return string(data)
}

// TestContextKeyArcadeAndPCStaySeparate : la version PC (roms/win) et la version arcade
// (roms/segaalls, « (APM3) ») du même jeu ont le même nom technique sans préfixe ; un ancien dossier
// dont le système est connu (.images) et différent n'est jamais pris par l'autre version, dans un
// sens comme dans l'autre, même s'il est le plus récent.
func TestContextKeyArcadeAndPCStaySeparate(t *testing.T) {
	s := testSyncer(t)
	saves := s.env.SavesDir
	gkPutSave(t, s, "Blade Strangers", 100)
	gkPutSave(t, s, "Blade Strangers (APM3)", 200)
	gkPut(t, saves, ".images/Blade Strangers", "/roms/win/Blade Strangers.wsquashfs")
	gkPut(t, saves, ".images/Blade Strangers (APM3)", "/roms/segaalls/Blade Strangers (APM3).wsquashfs")

	if key, notes := s.ContextKey("Blade Strangers", "win", ""); key != "bladestrangers" || gkSaveOf(s, key) != "Blade Strangers" {
		t.Fatalf("PC : clé %q, contenu %q (notes %q)", key, gkSaveOf(s, key), notes)
	}
	if gkSaveOf(s, "Blade Strangers (APM3)") != "Blade Strangers (APM3)" {
		t.Fatal("dossier arcade pris par la version PC")
	}
	key, notes := s.ContextKey("Blade Strangers (APM3)", "segaalls", "")
	if key != "segaallsbladestrangers" || gkSaveOf(s, key) != "Blade Strangers (APM3)" {
		t.Fatalf("arcade : clé %q, contenu %q (notes %q)", key, gkSaveOf(s, key), notes)
	}
	if gkSaveOf(s, "bladestrangers") != "Blade Strangers" {
		t.Errorf("contexte PC déplacé par la version arcade (notes %q)", notes)
	}
}

// TestContextKeyArcadeSparesPCKey : seul le contexte PC déjà migré existe (saves/bladestrangers, son
// identité win) ; le premier lancement de la version arcade n'y touche pas.
func TestContextKeyArcadeSparesPCKey(t *testing.T) {
	s := testSyncer(t)
	gkPutSave(t, s, "bladestrangers", 100)
	if err := s.SaveIdentity("bladestrangers", Identity{Name: "Blade Strangers", System: "win"}); err != nil {
		t.Fatal(err)
	}
	key, notes := s.ContextKey("Blade Strangers (APM3)", "segaalls", "")
	if key != "segaallsbladestrangers" {
		t.Fatalf("clé %q", key)
	}
	if gkSaveOf(s, "bladestrangers") != "bladestrangers" || gkExists(filepath.Join(s.env.SavesDir, key)) {
		t.Errorf("contexte PC déplacé vers %s (notes %q)", key, notes)
	}
}

// TestContextKeySystemFromRoms : rien de mémorisé (.images absent) : le système d'un ancien nom vient
// de l'image de ce nom exact dans les roms (Env.ImageSystem).
func TestContextKeySystemFromRoms(t *testing.T) {
	s := testSyncer(t)
	s.env.ImageSystem = func(name string) (string, bool) {
		switch name {
		case "Blade Strangers":
			return "win", true
		case "Blade Strangers (APM3)":
			return "segaalls", true
		}
		return "", false
	}
	gkPutSave(t, s, "Blade Strangers", 100)
	gkPutSave(t, s, "Blade Strangers (APM3)", 200)
	if key, notes := s.ContextKey("Blade Strangers", "", ""); gkSaveOf(s, key) != "Blade Strangers" {
		t.Fatalf("PC : clé %q, contenu %q (notes %q)", key, gkSaveOf(s, key), notes)
	}
	if key, notes := s.ContextKey("Blade Strangers (APM3)", "segaalls", ""); gkSaveOf(s, key) != "Blade Strangers (APM3)" {
		t.Fatalf("arcade : clé %q, contenu %q (notes %q)", key, gkSaveOf(s, key), notes)
	}
	if gkSaveOf(s, "bladestrangers") != "Blade Strangers" {
		t.Error("contexte PC déplacé par la version arcade")
	}
}
