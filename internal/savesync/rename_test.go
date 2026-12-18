package savesync

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// rnPutFile : écrit un fichier (dossiers créés) pour les tests de renommage.
func rnPutFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRenameContextMovesEverything(t *testing.T) {
	s := testSyncer(t)
	backups := t.TempDir()
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "jeuancien", 100)
	rnPutFile(t, syncStatePath(s.StateRoot(), "a", "jeuancien"))
	rnPutFile(t, syncStatePath(s.StateRoot(), "b", "jeuancien"))
	rnPutFile(t, filepath.Join(backups, "jeuancien-20261212-101010.tar.zst"))
	// Décor : une autre archive dont le nom commence par la même clé, et un autre jeu.
	rnPutFile(t, filepath.Join(backups, "jeuancienx-20261212-101010.tar.zst"))
	rnPutFile(t, filepath.Join(backups, "autre-20261212-101010.tar.zst"))

	res, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", backups)
	if err != nil {
		t.Fatalf("erreur : %v", err)
	}
	if !res.Moved || res.FromKey != "jeuancien" || res.ToKey != "jeunouveau" {
		t.Fatalf("résultat %+v", res)
	}
	if id, ok := s.LoadIdentity("jeunouveau"); !ok || id.Name != "Jeu Nouveau" {
		t.Errorf("identité %+v (présente %v)", id, ok)
	}
	if gkExists(filepath.Join(s.env.SavesDir, ".games", "jeuancien.json")) {
		t.Error("identité d'origine encore là")
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeunouveau", "pfx")) {
		t.Error("saves/jeunouveau absent")
	}
	if gkExists(filepath.Join(s.env.SavesDir, "jeuancien")) {
		t.Error("saves/jeuancien encore là")
	}
	for _, peer := range []string{"a", "b"} {
		if !gkExists(syncStatePath(s.StateRoot(), peer, "jeunouveau")) {
			t.Errorf("état %s non déplacé", peer)
		}
		if gkExists(syncStatePath(s.StateRoot(), peer, "jeuancien")) {
			t.Errorf("état %s d'origine encore là", peer)
		}
	}
	if !gkExists(filepath.Join(backups, "jeunouveau-20261212-101010.tar.zst")) {
		t.Error("archive non déplacée")
	}
	if gkExists(filepath.Join(backups, "jeuancien-20261212-101010.tar.zst")) {
		t.Error("archive d'origine encore là")
	}
	if !gkExists(filepath.Join(backups, "jeuancienx-20261212-101010.tar.zst")) {
		t.Error("archive d'un autre jeu déplacée")
	}
	if !gkExists(filepath.Join(backups, "autre-20261212-101010.tar.zst")) {
		t.Error("archive d'un tiers touchée")
	}
}

func TestRenameContextSameKey(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("f122", Identity{Name: "F1 22"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "f122", 100)
	res, err := s.RenameContext("F1 22", "F1® 22 (2022)", t.TempDir())
	if err != nil {
		t.Fatalf("erreur : %v", err)
	}
	if res.Moved || res.ToKey != "f122" {
		t.Fatalf("résultat %+v", res)
	}
	if id, _ := s.LoadIdentity("f122"); id.Name != "F1® 22 (2022)" {
		t.Errorf("nom non mis à jour : %+v", id)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "f122", "pfx")) {
		t.Error("saves/f122 déplacé")
	}
}

func TestRenameContextKeepsSteamGame(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("halflife", Identity{Name: "Half-Life", AppID: "1234"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "halflife", 100)
	res, err := s.RenameContext("Half-Life", "Half-Life Deluxe", t.TempDir())
	if err != nil {
		t.Fatalf("erreur : %v", err)
	}
	if res.Moved || res.ToKey != "halflife" {
		t.Fatalf("résultat %+v", res)
	}
	if id, _ := s.LoadIdentity("halflife"); id.Name != "Half-Life Deluxe" || id.AppID != "1234" {
		t.Errorf("identité %+v", id)
	}
	if gkExists(filepath.Join(s.env.SavesDir, ".games", "halflifedeluxe.json")) {
		t.Error("nouveau contexte créé pour un jeu Steam")
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "halflife", "pfx")) {
		t.Error("saves/halflife déplacé")
	}
}

func TestRenameContextCollision(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "jeuancien", 100)
	gkPutSave(t, s, "jeunouveau", 200)
	_, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", t.TempDir())
	if !errors.Is(err, ErrContextExists) {
		t.Fatalf("erreur %v, attendu ErrContextExists", err)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien touché malgré la collision")
	}
	if id, _ := s.LoadIdentity("jeuancien"); id.Name != "Jeu Ancien" {
		t.Errorf("identité modifiée : %+v", id)
	}
}

func TestRenameContextNothing(t *testing.T) {
	s := testSyncer(t)
	res, err := s.RenameContext("Rien Du Tout", "Autre Nom", t.TempDir())
	if err != nil {
		t.Fatalf("erreur : %v", err)
	}
	if res.Moved {
		t.Errorf("Moved vrai sans contexte : %+v", res)
	}
}

// rnLockDir : retire les droits d'écriture d'un dossier (rendu aux nettoyages du test).
func rnLockDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestRenameContextTargetIdentityCollision(t *testing.T) {
	s := testSyncer(t)
	// Le nom d'origine n'a que ses sauvegardes (pas d'identité) ; la cible a une identité seule.
	gkPutSave(t, s, "jeuancien", 100)
	if err := s.SaveIdentity("jeunouveau", Identity{Name: "Jeu Nouveau"}); err != nil {
		t.Fatal(err)
	}
	_, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", t.TempDir())
	if !errors.Is(err, ErrContextExists) {
		t.Fatalf("erreur %v, attendu ErrContextExists", err)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien déplacé malgré la collision")
	}
	if id, _ := s.LoadIdentity("jeunouveau"); id.Name != "Jeu Nouveau" {
		t.Errorf("identité de la cible modifiée : %+v", id)
	}
}

func TestRenameContextStateCollision(t *testing.T) {
	s := testSyncer(t)
	gkPutSave(t, s, "jeuancien", 100)
	// Le nom d'origine n'a pas d'état pour le pair a ; la cible en a déjà un.
	rnPutFile(t, syncStatePath(s.StateRoot(), "a", "jeunouveau"))
	_, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", t.TempDir())
	if !errors.Is(err, ErrContextExists) {
		t.Fatalf("erreur %v, attendu ErrContextExists", err)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien déplacé malgré la collision")
	}
}

func TestRenameContextBackupCollision(t *testing.T) {
	s := testSyncer(t)
	backups := t.TempDir()
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "jeuancien", 100)
	rnPutFile(t, filepath.Join(backups, "jeuancien-20261212-101010.tar.zst"))
	rnPutFile(t, filepath.Join(backups, "jeunouveau-20261212-101010.tar.zst"))
	_, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", backups)
	if !errors.Is(err, ErrContextExists) {
		t.Fatalf("erreur %v, attendu ErrContextExists", err)
	}
	if !gkExists(filepath.Join(backups, "jeuancien-20261212-101010.tar.zst")) {
		t.Error("archive d'origine déplacée malgré la collision")
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien déplacé malgré la collision")
	}
}

func TestRenameContextRollbackOnMoveFailure(t *testing.T) {
	s := testSyncer(t)
	backups := t.TempDir()
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "jeuancien", 100)
	rnPutFile(t, syncStatePath(s.StateRoot(), "a", "jeuancien"))
	rnPutFile(t, syncStatePath(s.StateRoot(), "b", "jeuancien"))
	rnPutFile(t, filepath.Join(backups, "jeuancien-20261212-101010.tar.zst"))
	// Le pair b ne peut pas être modifié : le déplacement échoue après ceux d'avant.
	rnLockDir(t, filepath.Dir(syncStatePath(s.StateRoot(), "b", "jeuancien")))

	res, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", backups)
	if err == nil {
		t.Fatal("erreur attendue")
	}
	if res.Moved {
		t.Errorf("Moved vrai après échec : %+v", res)
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien non restauré")
	}
	if !gkExists(syncStatePath(s.StateRoot(), "a", "jeuancien")) {
		t.Error("état du pair a non restauré")
	}
	if !gkExists(syncStatePath(s.StateRoot(), "b", "jeuancien")) {
		t.Error("état du pair b disparu")
	}
	if !gkExists(filepath.Join(backups, "jeuancien-20261212-101010.tar.zst")) {
		t.Error("archive non restaurée")
	}
	if id, _ := s.LoadIdentity("jeuancien"); id.Name != "Jeu Ancien" {
		t.Errorf("identité d'origine : %+v", id)
	}
	if gkExists(filepath.Join(s.env.SavesDir, ".games", "jeunouveau.json")) {
		t.Error("identité de la cible restée après échec")
	}
}

func TestRenameContextRollbackOnIdentityFailure(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	gkPutSave(t, s, "jeuancien", 100)
	rnPutFile(t, syncStatePath(s.StateRoot(), "a", "jeuancien"))
	// L'identité ne peut pas être réécrite : les déplacements faits avant doivent être annulés.
	rnLockDir(t, s.identityDir())

	if _, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", t.TempDir()); err == nil {
		t.Fatal("erreur attendue")
	}
	if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
		t.Error("saves/jeuancien non restauré")
	}
	if !gkExists(syncStatePath(s.StateRoot(), "a", "jeuancien")) {
		t.Error("état non restauré")
	}
	if id, _ := s.LoadIdentity("jeuancien"); id.Name != "Jeu Ancien" {
		t.Errorf("identité d'origine : %+v", id)
	}
}

func TestRenameContextRefusesSpecialNames(t *testing.T) {
	cases := []struct{ name, from, to string }{
		{"dossier source", "dossier:Mes Saves", "Autre"},
		{"switch source", "switch:Jeu", "Autre"},
		{"dossier cible", "Jeu Ancien", "dossier:Mes Saves"},
		{"switch cible", "Jeu Ancien", "switch:Jeu"},
		{"cible avec séparateur", "Jeu Ancien", "a/b"},
		{"cible vide", "Jeu Ancien", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := testSyncer(t)
			if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
				t.Fatal(err)
			}
			gkPutSave(t, s, "jeuancien", 100)
			res, err := s.RenameContext(c.from, c.to, t.TempDir())
			if err == nil {
				t.Fatalf("erreur attendue, résultat %+v", res)
			}
			if res.Moved {
				t.Errorf("Moved vrai : %+v", res)
			}
			if !gkExists(filepath.Join(s.env.SavesDir, "jeuancien", "pfx")) {
				t.Error("saves/jeuancien touché")
			}
			if id, _ := s.LoadIdentity("jeuancien"); id.Name != "Jeu Ancien" {
				t.Errorf("identité modifiée : %+v", id)
			}
		})
	}
}

// TestRenameContextCopyMode : mode copy, les sauvegardes sont dans la copie de travail et la mise de
// côté : elles suivent le nouveau nom, même si un point de montage vide existe déjà sous la clé.
func TestRenameContextCopyMode(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	wine := filepath.Join(s.env.CacheDir, "wine")
	save := filepath.Join("drive_c", "users", "steamuser", "Documents", "save.dat")
	rnPutFile(t, filepath.Join(wine, "jeuancien", ".wsquashfs_cache"))
	rnPutFile(t, filepath.Join(wine, "jeuancien", save))
	rnPutFile(t, filepath.Join(s.copyUsersStash("jeuancien"), "steamuser", "Documents", "stash.dat"))
	if err := os.MkdirAll(filepath.Join(wine, "jeunouveau"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", "")
	if err != nil || !res.Moved {
		t.Fatalf("résultat %+v, erreur %v", res, err)
	}
	if n := len(CollectSaveFiles(s.UsersDir("jeunouveau"))); n != 1 {
		t.Errorf("%d sauvegarde(s) sous la nouvelle clé, attendu 1", n)
	}
	if !gkExists(filepath.Join(s.copyUsersStash("jeunouveau"), "steamuser", "Documents", "stash.dat")) {
		t.Error("mise de côté non déplacée")
	}
	if gkExists(filepath.Join(wine, "jeuancien")) || gkExists(s.copyUsersStash("jeuancien")) {
		t.Error("reste sous l'ancienne clé")
	}
}

// TestRenameContextCopyModeCollision : une copie de travail ou une mise de côté déjà là : refus, rien de touché.
func TestRenameContextCopyModeCollision(t *testing.T) {
	for _, taken := range []string{"wine", "copy-users"} {
		s := testSyncer(t)
		src := filepath.Join(s.env.CacheDir, "wine", "jeuancien")
		rnPutFile(t, filepath.Join(src, ".wsquashfs_cache"))
		rnPutFile(t, filepath.Join(s.env.CacheDir, taken, "jeunouveau", "x"))
		if _, err := s.RenameContext("jeuancien", "Jeu Nouveau", ""); !errors.Is(err, ErrContextExists) {
			t.Errorf("%s : erreur %v, attendu ErrContextExists", taken, err)
		}
		if !gkExists(filepath.Join(src, ".wsquashfs_cache")) {
			t.Errorf("%s : copie d'origine déplacée malgré le refus", taken)
		}
	}
}

// TestRenameContextCopyModeRollback : échec après le déplacement de la copie et du chemin d'image :
// tout revient, y compris un ancien chemin remplacé.
func TestRenameContextCopyModeRollback(t *testing.T) {
	s := testSyncer(t)
	if err := s.SaveIdentity("jeuancien", Identity{Name: "Jeu Ancien"}); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(s.env.CacheDir, "wine", "jeuancien", ".wsquashfs_cache")
	rnPutFile(t, src)
	rnPutFile(t, s.imageRecord("jeuancien"))
	if err := os.WriteFile(s.imageRecord("jeunouveau"), []byte("reste"), 0o644); err != nil {
		t.Fatal(err)
	}
	rnLockDir(t, s.identityDir())
	if _, err := s.RenameContext("Jeu Ancien", "Jeu Nouveau", ""); err == nil {
		t.Fatal("erreur attendue")
	}
	if !gkExists(src) {
		t.Error("copie de travail non remise")
	}
	for key, want := range map[string]string{"jeuancien": "x", "jeunouveau": "reste"} {
		if got, _ := os.ReadFile(s.imageRecord(key)); string(got) != want {
			t.Errorf(".images/%s = %q, attendu %q", key, got, want)
		}
	}
}

// TestRenameImageRecord : le chemin mémorisé suit l'image renommée, et seulement elle.
func TestRenameImageRecord(t *testing.T) {
	for _, c := range []struct{ name, recorded, present, want string }{
		{"image renommée", "Vieux.wsquashfs", "Neuf.wsquashfs", "Neuf.wsquashfs"},
		{"dossier .pc", "Vieux.pc", "Neuf.pc", "Neuf.pc"},
		{"ancienne image toujours là", "Vieux.wsquashfs", "Vieux.wsquashfs", "Vieux.wsquashfs"},
		{"nouvelle image absente", "Vieux.wsquashfs", "Autre.wsquashfs", "Vieux.wsquashfs"},
		{"autre jeu", "Autre.wsquashfs", "Neuf.wsquashfs", "Autre.wsquashfs"},
	} {
		s := testSyncer(t)
		roms := t.TempDir()
		rnPutFile(t, filepath.Join(roms, c.present))
		rnPutFile(t, s.imageRecord("vieux"))
		if err := os.WriteFile(s.imageRecord("vieux"), []byte(filepath.Join(roms, c.recorded)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := s.RenameImageRecord("vieux", "Vieux", "Neuf"); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(s.imageRecord("vieux")); string(got) != filepath.Join(roms, c.want)+"\n" {
			t.Errorf("%s : %q", c.name, got)
		}
	}
	if err := testSyncer(t).RenameImageRecord("inconnu", "Vieux", "Neuf"); err != nil {
		t.Errorf("jamais lancé : %v", err)
	}
}
