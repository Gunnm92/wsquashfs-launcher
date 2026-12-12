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
