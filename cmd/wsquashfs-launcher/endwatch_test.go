package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeProc : processus factice sous un faux /proc (cmdline, environ, comm, stat).
func fakeProc(t *testing.T, root string, pid, ppid int, comm string, args []string, env ...string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cmdline", strings.Join(args, "\x00")+"\x00")
	write("environ", strings.Join(env, "\x00")+"\x00")
	write("comm", comm+"\n")
	write("stat", fmt.Sprintf("%d (%s) S %d 1 1 0 -1", pid, comm, ppid))
}

func useFakeProc(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := procRoot
	procRoot = root
	t.Cleanup(func() { procRoot = old })
	return root
}

func TestIsWindowsArgv0(t *testing.T) {
	for a, want := range map[string]bool{
		`S:\Tempest\Binaries\Win64\Tempest-Win64-Shipping.exe`: true,
		`c:\windows\system32\umu.exe`:                          true,
		`\\?\X:\.local\share\Steam\xalia\xalia.exe`:            true,
		`Z:/config/game.exe`:                                   true,
		`/usr/bin/python3`:                                     false,
		`python3`:                                              false,
		`C:`:                                                   false,
	} {
		if got := isWindowsArgv0(a); got != want {
			t.Errorf("isWindowsArgv0(%q) = %v, attendu %v", a, got, want)
		}
	}
}

func TestIsSystemWinPath(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\windows\system32\services.exe`: true,
		`c:\windows\system32\umu.exe`:      true,
		`C:\WINDOWS\syswow64\explorer.exe`: true,
		`\\?\X:\.local\share\Steam\compatibilitytools.d\proton\files\share\wine/../xalia/xalia.exe`: true,
		`S:\Tempest\Binaries\Win64\Tempest-Win64-Shipping.exe`:                                      false,
		`C:\Program Files\Game\game.exe`:                                                            false,
		`C:\windowsgame\game.exe`:                                                                   false,
	} {
		if got := isSystemWinPath(p); got != want {
			t.Errorf("isSystemWinPath(%q) = %v, attendu %v", p, got, want)
		}
	}
}

// TestPrefixWinProcs : seuls les processus Windows du préfixe (sous-chemin pfx/ compris) sont
// relevés ; ceux d'un autre jeu au nom proche et les processus Unix sont ignorés.
func TestPrefixWinProcs(t *testing.T) {
	root := useFakeProc(t)
	prefix := "/cache/wine/Tempest Rising"
	fakeProc(t, root, 10, 1, "GameThread", []string{`S:\Tempest\Binaries\Win64\Tempest-Win64-Shipping.exe`}, "WINEPREFIX="+prefix+"/pfx/")
	fakeProc(t, root, 11, 1, "umu.exe", []string{`c:\windows\system32\umu.exe`, "x"}, "WINEPREFIX="+prefix+"/pfx/")
	fakeProc(t, root, 12, 1, "services.exe", []string{`C:\windows\system32\services.exe`}, "WINEPREFIX="+prefix)
	fakeProc(t, root, 13, 1, "game.exe", []string{`C:\Game\game.exe`}, "WINEPREFIX="+prefix+" 2")
	fakeProc(t, root, 14, 1, "python3", []string{"python3", "proton"}, "WINEPREFIX="+prefix+"/pfx/")
	fakeProc(t, root, 15, 1, "wineserver", []string{"/proton/bin/wineserver"}, "WINEPREFIX="+prefix+"/pfx/")

	procs := prefixWinProcs(prefix)
	if len(procs) != 3 {
		t.Fatalf("processus du préfixe : %+v", procs)
	}
	game := gameProcs(procs)
	if len(game) != 1 || game[0].pid != 10 || game[0].name != "tempest-win64-shipping.exe" {
		t.Fatalf("processus du jeu : %+v", game)
	}
	if got := procNames(procs); got != "services.exe, tempest-win64-shipping.exe, umu.exe" {
		t.Errorf("noms : %q", got)
	}
	if got := prefixServers(prefix); len(got) != 1 || got[0] != 15 {
		t.Errorf("wineserver : %v", got)
	}
}

// TestRelativeArgv0IsGame : un jeu démarré par son lanceur avec un nom relatif (argv0 « game.exe », ou
// « game » sans extension) est un processus du jeu ; la chaîne Unix et les services de Wine n'en sont pas.
func TestRelativeArgv0IsGame(t *testing.T) {
	root := useFakeProc(t)
	env := "WINEPREFIX=/cache/wine/Jeu/pfx/"
	wine := func(pid int, exe string, args ...string) {
		fakeProc(t, root, pid, 1, "x", args, env)
		if err := os.Symlink(exe, filepath.Join(root, strconv.Itoa(pid), "exe")); err != nil {
			t.Fatal(err)
		}
	}
	wine(10, "/ge/files/bin/wine64-preloader", "game.exe", "-windowed")
	wine(11, "/ge/files/lib/wine/x86_64-unix/wine", "game")
	wine(12, "/opt/wine/bin/wine-preloader", `bin\Jeu.exe`)
	wine(20, "/ge/files/bin/wine64-preloader", "winedevice.exe")
	wine(21, "/ge/files/bin/wine64-preloader", `C:\windows\system32\services.exe`)
	wine(30, "/usr/bin/python3.11", "python3", "/ge/proton", "waitforexitandrun", "game.exe")
	wine(31, "/ge/files/bin/wineserver", "/ge/files/bin/wineserver", "-w")
	wine(32, "/ge/files/bin/wine64-preloader", "/ge/files/bin/wine64", "game.exe") // pas encore démarré
	wine(33, "/usr/bin/bash", "bash", "/usr/bin/winetricks")

	pids := map[int]bool{}
	for _, p := range prefixWinProcs("/cache/wine/Jeu") {
		pids[p.pid] = !p.system
	}
	want := map[int]bool{10: true, 11: true, 12: true, 20: false, 21: false}
	if fmt.Sprint(pids) != fmt.Sprint(want) {
		t.Fatalf("processus du préfixe (pid:jeu) : %v, attendu %v", pids, want)
	}
}

// TestDescendants : toute la chaîne sous la commande du jeu (umu-run → bwrap → pv-adverb → …).
func TestDescendants(t *testing.T) {
	root := useFakeProc(t)
	fakeProc(t, root, 100, 1, "umu-run", []string{"umu-run"})
	fakeProc(t, root, 101, 100, "srt-bwrap", []string{"bwrap"})
	fakeProc(t, root, 102, 101, "pv-adverb", []string{"pv-adverb"})
	fakeProc(t, root, 103, 102, "wineserver", []string{"wineserver"})
	fakeProc(t, root, 200, 1, "autre", []string{"autre"})
	got := descendants(100)
	if fmt.Sprint(got) != "[101 102 103]" {
		t.Fatalf("descendants : %v", got)
	}
}

// TestStopPidFile : le fichier ne répond que si son lanceur tourne encore ; un fichier périmé
// est retiré, et removeStopPid ne retire que celui de ce lanceur.
func TestStopPidFile(t *testing.T) {
	isolateState(t)
	conf.cacheDir = t.TempDir()
	root := useFakeProc(t)
	self := os.Getpid()
	fakeProc(t, root, self, 1, "wsquashfs-launc", []string{"/config/.local/bin/wsquashfs-launcher", "Jeu.wsquashfs"})

	writeStopPid("Jeu")
	if got := readStopPid("Jeu"); got != self {
		t.Fatalf("PID lu : %d, attendu %d", got, self)
	}
	if got := runningStopGames(); fmt.Sprint(got) != "[Jeu]" {
		t.Fatalf("jeux en cours : %v", got)
	}

	// Fichier d'un autre lanceur (PID réutilisé par un autre programme) : périmé, retiré.
	fakeProc(t, root, 4242, 1, "bash", []string{"/bin/bash"})
	if err := os.WriteFile(stopPidFile("Autre"), []byte("4242\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readStopPid("Autre"); got != 0 {
		t.Fatalf("PID d'un autre programme accepté : %d", got)
	}
	if _, err := os.Stat(stopPidFile("Autre")); !os.IsNotExist(err) {
		t.Fatal("fichier périmé non retiré")
	}

	// Second lancement refusé : il ne retire pas le fichier du premier.
	if err := os.WriteFile(stopPidFile("Jeu"), []byte("4243\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removeStopPid("Jeu")
	if _, err := os.Stat(stopPidFile("Jeu")); err != nil {
		t.Fatal("fichier d'un autre lanceur retiré")
	}
	writeStopPid("Jeu")
	removeStopPid("Jeu")
	if _, err := os.Stat(stopPidFile("Jeu")); !os.IsNotExist(err) {
		t.Fatal("fichier de ce lanceur non retiré")
	}
}

func TestParseArgsStop(t *testing.T) {
	o, err := parseArgs([]string{"--stop", "Tempest Rising"})
	if err != nil || o.action != "stop" || fmt.Sprint(o.cmdArgs) != "[Tempest Rising]" {
		t.Fatalf("--stop : %+v, %v", o, err)
	}
	o, err = parseArgs([]string{"--stop"})
	if err != nil || o.action != "stop" || len(o.cmdArgs) != 0 {
		t.Fatalf("--stop sans jeu : %+v, %v", o, err)
	}
}

// TestLauncherPIDByShortName : un jeu lancé par le nom court (argv[0] « ws ») reste reconnu par --stop
// et l'icône ; un autre programme nommé ws, non.
func TestLauncherPIDByShortName(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep absent")
	}
	data, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	for exe, want := range map[string]bool{"wsquashfs-launcher": true, "autre": false} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, exe), data, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "ws")
		if err := os.Symlink(exe, link); err != nil {
			t.Fatal(err)
		}
		c := exec.Command(link, "30")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		// Start rend la main pendant execve : /proc/PID/cmdline n'est rempli qu'un peu après.
		for i := 0; i < 100 && len(readCmdline(c.Process.Pid)) == 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if got := isLauncherPID(c.Process.Pid); got != want {
			t.Errorf("ws -> %s : isLauncherPID = %v, attendu %v", exe, got, want)
		}
		_ = c.Process.Kill()
		_ = c.Wait()
	}
}
