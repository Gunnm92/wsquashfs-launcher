package setup

import (
	"crypto/md5" //nolint:gosec // empreinte de la source
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fsr4Setup : HOME vide, vraie installation, faux curl. manifest : archive annoncée ("" : injoignable) ;
// la bonne archive, servie ou dans le cache de Proton, contient content.
func fsr4Setup(t *testing.T, content string, announced bool) (archive, name, log string) {
	t.Helper()
	xz, err := exec.LookPath("xz")
	if err != nil {
		t.Skip("xz absent")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	src := filepath.Join(t.TempDir(), "dll")
	writeExec(t, src, content)
	out, err := exec.Command(xz, "-zc", src).Output()
	if err != nil {
		t.Fatal(err)
	}
	archive = src + ".xz"
	if err := os.WriteFile(archive, out, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte(content)) //nolint:gosec // empreinte de la source
	name = "amdxcffx64_v4.1.1_" + strings.ToUpper(hex.EncodeToString(sum[:])) + ".xz"
	bin := t.TempDir()
	log = filepath.Join(bin, "curl.log")
	manifest := "exit 22"
	if announced {
		manifest = `printf '{"fsr_40_drv":[{"download_url":"https://x/` + name + `"},{"download_url":"https://x/amdxcffx64_v9_` + strings.Repeat("0", 32) + `.xz","is_dev_file":true}]}'; exit 0`
	}
	writeExec(t, filepath.Join(bin, "curl"), "#!/bin/sh\necho \"$*\" >> "+log+"\ncase \"$*\" in *manifest.json*) "+manifest+
		";; esac\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && cp "+archive+" \"$2\"; shift; done\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	oldDry, oldDir, oldCount := dryRun, fsr4Dir, setupCount
	dryRun, fsr4Dir = false, filepath.Join(home, "fsr4")
	t.Cleanup(func() { dryRun, fsr4Dir, setupCount = oldDry, oldDir, oldCount })
	return archive, name, log
}

func fsr4Files(t *testing.T) (dll, version string) {
	t.Helper()
	d, _ := os.ReadFile(filepath.Join(fsr4Dir, "amdxcffx64.dll"))
	v, _ := os.ReadFile(filepath.Join(fsr4Dir, "VERSION"))
	return string(d), strings.TrimSpace(string(v))
}

func TestFsr4Downloaded(t *testing.T) {
	_, name, log := fsr4Setup(t, "MZ dll", true)
	if !downloadFsr4() {
		t.Fatal("échec")
	}
	if dll, v := fsr4Files(t); dll != "MZ dll" || v != "4.1.1" {
		t.Fatalf("DLL %q, version %q", dll, v)
	}
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), fsr4Source+name) {
		t.Fatalf("archive non demandée à la source : %s", data)
	}
	// À jour : rien n'est téléchargé de nouveau.
	_ = os.Remove(log)
	if !downloadFsr4() {
		t.Fatal("échec alors que tout est à jour")
	}
	if data, _ := os.ReadFile(log); strings.Contains(string(data), ".xz") {
		t.Fatalf("téléchargé de nouveau : %s", data)
	}
}

func TestFsr4FromProtonCache(t *testing.T) {
	for _, announced := range []bool{true, false} {
		archive, name, log := fsr4Setup(t, "MZ cache", announced)
		data, _ := os.ReadFile(archive)
		writeExec(t, filepath.Join(protonUpscalers(), name), string(data))
		if !downloadFsr4() {
			t.Fatalf("échec (source joignable : %v)", announced)
		}
		if dll, _ := fsr4Files(t); dll != "MZ cache" {
			t.Fatalf("DLL %q", dll)
		}
		if curl, _ := os.ReadFile(log); strings.Contains(string(curl), ".xz") {
			t.Fatalf("téléchargé malgré le cache : %s", curl)
		}
	}
}

func TestFsr4BadChecksumKeepsInstalled(t *testing.T) {
	archive, _, _ := fsr4Setup(t, "MZ dll", true)
	writeExec(t, filepath.Join(fsr4Dir, "amdxcffx64.dll"), "ancienne")
	writeExec(t, filepath.Join(fsr4Dir, "VERSION"), "4.0.0\n")
	other := filepath.Join(t.TempDir(), "autre")
	writeExec(t, other, "autre contenu")
	out, _ := exec.Command("xz", "-zc", other).Output()
	_ = os.WriteFile(archive, out, 0o644)
	if downloadFsr4() {
		t.Fatal("archive altérée acceptée")
	}
	if dll, v := fsr4Files(t); dll != "ancienne" || v != "4.0.0" {
		t.Fatalf("version installée perdue : %q %q", dll, v)
	}
}

func TestFsr4Offline(t *testing.T) {
	fsr4Setup(t, "MZ dll", false)
	if downloadFsr4() {
		t.Fatal("succès sans source ni cache")
	}
	writeExec(t, filepath.Join(fsr4Dir, "amdxcffx64.dll"), "ancienne")
	if !downloadFsr4() {
		t.Fatal("hors ligne : la version installée devait rester")
	}
}
