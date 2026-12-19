package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAgentGameVersion : l'agent lit GAME_VERSION comme le lanceur (dossier de jeu, surcharge d'abord).
func TestAgentGameVersion(t *testing.T) {
	read := agentEnv().GameVersion
	if read == nil {
		t.Fatal("agentEnv sans GameVersion")
	}
	game := filepath.Join(t.TempDir(), "Jeu.pc")
	if err := os.Mkdir(game, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := read(game); got != "" {
		t.Errorf("sans autorun : %q", got)
	}
	if err := os.WriteFile(filepath.Join(game, "autorun.cmd"), []byte("CMD=a.exe\r\nGAME_VERSION=\"1.3\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := read(game); got != "1.3" {
		t.Errorf("autorun.cmd : %q", got)
	}
	if err := os.WriteFile(game+".autorun", []byte("GAME_VERSION=1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := read(game); got != "1.4" {
		t.Errorf("surcharge : %q", got)
	}
}
