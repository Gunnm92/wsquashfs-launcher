package savesync

import (
	"os"
	"path/filepath"
	"slices"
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
// TestContextKeyKeepsKeyInUse : saves/<clé> existe (plus ancien) et un ancien nom a des sauvegardes plus
// récentes : la clé n'est pas renommée, l'ancien dossier reste intact, c'est signalé.
// TestContextKeySavelessKeepsDataOutOfKey : la clé n'existe que comme copie de travail (mode copy)
// avec des sauvegardes ; un ancien nom sans sauvegarde a une couche saves/<ancien>. La couche ne
// passe pas sous la clé (elle masquerait la copie) ; seuls .images et l'état suivent.
func TestNameKeyReceivedNames(t *testing.T) {
	s := testSyncer(t)
	if got := s.NameKey("Split Fiction"); got != "splitfiction" {
		t.Errorf("NameKey(Split Fiction) = %q", got)
	}
	gkPutSave(t, s, "splitfiction", 100)
	if got := s.NameKey("splitfiction"); got != "splitfiction" {
		t.Errorf("NameKey(splitfiction) = %q", got)
	}
	// Le contexte dont l'identité porte ce nom, même si sa clé vient d'un numéro Steam.
	if err := s.SaveIdentity("oldname", Identity{Name: "New Name", AppID: "123"}); err != nil {
		t.Fatal(err)
	}
	if got := s.NameKey("New Name"); got != "oldname" {
		t.Errorf("NameKey(New Name) = %q", got)
	}
	for _, n := range []string{"dossier:Notes", "switch:0100ABCD"} {
		if got := s.NameKey(n); got != n {
			t.Errorf("NameKey(%q) = %q", n, got)
		}
	}
}

// TestKeyOfServesOldFolder : un contexte pas encore migré (saves/<ancien nom>, copie de travail ou
// mise de côté) est servi sous son nom ; NameKey donne toujours la clé de rattachement (verrou).
// gkSaveOf : contenu de la sauvegarde posée par gkPutSave dans saves/<dir> ("" si absente).
func gkSaveOf(s *Syncer, dir string) string {
	data, _ := os.ReadFile(filepath.Join(s.env.SavesDir, dir, "pfx", "drive_c", "users", "steamuser", "Documents", "Game", "save.sav"))
	return string(data)
}

// TestContextKeyArcadeAndPCStaySeparate : la version PC (roms/win) et la version arcade
// (roms/segaalls, « (APM3) ») du même jeu ont le même nom technique sans préfixe ; un ancien dossier
// dont le système est connu (.images) et différent n'est jamais pris par l'autre version, dans un
// sens comme dans l'autre, même s'il est le plus récent.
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
// TestContextKeyLeavesOldNames : plus de migration (tous les clients sont au nom technique depuis le
// 2026-12-12) : un dossier à l'ancien nom exact reste tel quel, la clé est le nom technique.
func TestContextKeyLeavesOldNames(t *testing.T) {
	s := testSyncer(t)
	gkPutSave(t, s, "Split Fiction", 100)
	key, notes := s.ContextKey("Split Fiction", "win", "")
	if key != "splitfiction" {
		t.Fatalf("clé %q", key)
	}
	if gkSaveOf(s, "Split Fiction") != "Split Fiction" || gkExists(filepath.Join(s.env.SavesDir, key)) {
		t.Errorf("ancien dossier déplacé (notes %q)", notes)
	}
	if len(notes) != 0 {
		t.Errorf("notes %q", notes)
	}
	if id, ok := s.LoadIdentity(key); !ok || id.Name != "Split Fiction" || id.System != "win" {
		t.Errorf("identité %+v", id)
	}
}

// TestKeyAmongSkipsEmptyNamesake : deux contextes au même nom d'affichage (copie installée hors de
// roms/, image d'une autre plateforme) : celui que has reconnaît, pas le premier par ordre alphabétique.
func TestKeyAmongSkipsEmptyNamesake(t *testing.T) {
	s := testSyncer(t)
	for _, k := range []string{"arcadegame", "exaarcadegame", "segaallsarcadegame"} {
		if err := s.SaveIdentity(k, Identity{Name: "Arcade Game"}); err != nil {
			t.Fatal(err)
		}
	}
	in := func(keys ...string) func(string) bool {
		return func(k string) bool { return slices.Contains(keys, k) }
	}
	for _, c := range []struct {
		name string
		has  func(string) bool
		want string
	}{
		{"un seul homonyme reconnu", in("segaallsarcadegame"), "segaallsarcadegame"},
		{"clé habituelle reconnue", in("arcadegame", "segaallsarcadegame"), "arcadegame"},
		{"deux homonymes : pas de choix", in("exaarcadegame", "segaallsarcadegame"), "arcadegame"},
		{"aucun", in(), "arcadegame"},
	} {
		if got := s.KeyAmong("Arcade Game", c.has); got != c.want {
			t.Errorf("%s : %q, attendu %q", c.name, got, c.want)
		}
	}
}
