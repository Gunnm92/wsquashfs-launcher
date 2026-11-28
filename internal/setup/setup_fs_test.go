package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wsquashfs-launcher/internal/ui"
)

// TestRunOptionsWithoutDashes : les options de --setup s'écrivent sans tirets (comme --agent stop,
// --sync status) ; les anciennes formes (--yes, -y, --agent…) sont refusées sans rien installer.
func TestRunOptionsWithoutDashes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { assumeYes, dryRun = false, false })
	t.Cleanup(ui.SetOutput(&bytes.Buffer{}, &bytes.Buffer{}))
	for _, old := range []string{"--yes", "-y", "--dry-run", "-n", "--uninstall", "-u", "--help", "-h", "--agent", "agent"} {
		if code := Run([]string{old}, Env{}); code != 1 {
			t.Errorf("--setup %s : code %d, attendu 1 (option refusée)", old, code)
		}
	}
	if code := Run([]string{"help"}, Env{}); code != 0 {
		t.Errorf("--setup help : code %d", code)
	}
}

// installTree : une copie ratée laisse l'ancienne version en place.
func TestInstallTreeKeepsOldOnFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "runner")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dst, "v"), []byte("ancien"), 0o644)
	if installTree(filepath.Join(dir, "absent"), dst) == nil {
		t.Fatal("copie d'une source absente acceptée")
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); !bytes.Equal(data, []byte("ancien")) {
		t.Fatal("ancienne version perdue après un échec")
	}
	src := filepath.Join(dir, "src")
	_ = os.MkdirAll(src, 0o755)
	_ = os.WriteFile(filepath.Join(src, "v"), []byte("nouveau"), 0o644)
	if err := installTree(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "v")); !bytes.Equal(data, []byte("nouveau")) {
		t.Fatalf("contenu %q, attendu nouveau", data)
	}
	if pathExists(dst+".new") || pathExists(dst+".old") {
		t.Error("dossiers intermédiaires restés")
	}
}

// TestMkTempDirInCache : téléchargements de --setup dans le cache du lanceur,
// pas dans /tmp (tmpfs) ; restes de plus d'un jour retirés, récents gardés (28/11).
func TestMkTempDirInCache(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("WSQUASHFS_CACHE", cache)
	root := filepath.Join(cache, "setup")
	stale := filepath.Join(root, "wsq-setup.ancien")
	fresh := filepath.Join(root, "wsq-setup.recent")
	for _, d := range []string{stale, fresh} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatal(err)
	}
	d, err := mkTempDir()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(d) != root {
		t.Fatalf("dossier temporaire hors du cache : %s", d)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("reste de plus d'un jour gardé")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("dossier récent retiré (--setup peut-être en cours)")
	}
}
