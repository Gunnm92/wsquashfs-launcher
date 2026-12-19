package steam

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeSteam : HOME avec un Steam (deux comptes) et un faux /proc.
func fakeSteam(t *testing.T) Client {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, ".local/share/Steam")
	write(t, filepath.Join(root, "config/loginusers.vdf"), `"users"
{
	"76561197960265829"
	{
		"AccountName"		"ancien"
		"Timestamp"		"100"
	}
	"76561197960265930"
	{
		"AccountName"		"un \"nom\" }"
		"timestamp"		"200"
	}
}
`)
	write(t, filepath.Join(root, "userdata/101/config/x"), "")
	write(t, filepath.Join(root, "userdata/202/config/x"), "")
	if err := os.MkdirAll(filepath.Join(home, ".steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(home, ".steam/steam")); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(home, "proc")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	return Client{Home: home, Proc: proc}
}

// process : un faux processus.
func process(t *testing.T, c Client, pid, parent int, comm string, args, env []string) {
	t.Helper()
	dir := filepath.Join(c.Proc, strconv.Itoa(pid))
	write(t, filepath.Join(dir, "comm"), comm+"\n")
	write(t, filepath.Join(dir, "stat"), strconv.Itoa(pid)+" ("+comm+") S "+strconv.Itoa(parent)+" 0 0")
	write(t, filepath.Join(dir, "cmdline"), strings.Join(args, "\x00")+"\x00")
	write(t, filepath.Join(dir, "environ"), strings.Join(env, "\x00")+"\x00")
}

func TestUserLastSignedIn(t *testing.T) {
	c := fakeSteam(t)
	u, err := c.User()
	if err != nil || filepath.Base(u.Dir) != "202" {
		t.Fatalf("compte %q, %v : le dernier connecté est 202", u.Dir, err)
	}
	// MostRecent l'emporte sur la date.
	p := filepath.Join(c.Home, ".local/share/Steam/config/loginusers.vdf")
	data, _ := os.ReadFile(p)
	write(t, p, strings.Replace(string(data), `"ancien"`, `"ancien" "MostRecent" "1"`, 1))
	if u, _ = c.User(); filepath.Base(u.Dir) != "101" {
		t.Fatalf("compte %q : MostRecent est 101", u.Dir)
	}
	// Sans liste : un seul dossier de compte, sinon refus.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, err = c.User(); !errors.Is(err, ErrAbsent) {
		t.Fatalf("deux comptes sans liste : %v", err)
	}
	if err := os.RemoveAll(filepath.Join(c.Home, ".local/share/Steam/userdata/101")); err != nil {
		t.Fatal(err)
	}
	if u, err = c.User(); err != nil || filepath.Base(u.Dir) != "202" {
		t.Fatalf("seul compte : %q %v", u.Dir, err)
	}
	if _, err = (Client{Home: t.TempDir(), Proc: c.Proc}).User(); !errors.Is(err, ErrAbsent) {
		t.Fatalf("sans Steam : %v", err)
	}
}

func TestLoadSave(t *testing.T) {
	c := fakeSteam(t)
	u, _ := c.User()
	f, err := u.Load()
	if err != nil || len(f.Entries()) != 0 {
		t.Fatalf("fichier absent : %v", err)
	}
	write(t, u.shortcuts(), string(exempleVDF()))
	if err := os.Chmod(u.shortcuts(), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err = u.Load()
	if err != nil {
		t.Fatal(err)
	}
	f.Remove(f.Entries()[0])
	if err := u.Save(f); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(u.shortcuts() + ".wsquashfs.bak"); string(b) != string(exempleVDF()) {
		t.Error("sauvegarde du fichier d'avant absente")
	}
	if st, _ := os.Stat(u.shortcuts()); st.Mode().Perm() != 0o600 {
		t.Errorf("droits %v", st.Mode().Perm())
	}
	if f, _ = u.Load(); len(f.Entries()) != 1 {
		t.Error("raccourci non retiré")
	}
	// Une série d'écritures rapprochées (le jeu, puis son icône) garde le fichier d'avant la série
	bak := u.shortcuts() + ".wsquashfs.bak"
	f.Remove(f.Entries()[0])
	if err := u.Save(f); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(bak); string(b) != string(exempleVDF()) {
		t.Error("sauvegarde d'avant la série remplacée")
	}
	old := time.Now().Add(-2 * backupKeep)
	if err := os.Chtimes(bak, old, old); err != nil {
		t.Fatal(err)
	}
	if err := u.Save(f); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(bak); string(b) == string(exempleVDF()) {
		t.Error("ancienne sauvegarde jamais renouvelée")
	}
	write(t, u.shortcuts(), "abîmé")
	if _, err = u.Load(); !errors.Is(err, ErrFormat) {
		t.Errorf("fichier abîmé : %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(u.Dir, "config", "*.tmp*"))
	if len(files) != 0 {
		t.Errorf("fichiers temporaires laissés : %v", files)
	}
}

const pngData = "\x89PNG\r\n\x1a\nimage"
const jpegData = "\xff\xd8\xff\xe0image"

func TestArt(t *testing.T) {
	c := fakeSteam(t)
	u, _ := c.User()
	grid := filepath.Join(u.Dir, "config/grid")
	for _, f := range []string{"7p.jpg", "7.png", "7_logo.png", "7_icon.ico", "7.json", "77p.jpg", "7_hero.png"} {
		write(t, filepath.Join(grid, f), "avant")
	}
	if got := u.Art()[7]; !slices.Equal(got, []string{"cover", "banner", "hero", "logo", "icon"}) {
		t.Errorf("images présentes : %v", got)
	}
	if path, err := u.PutArt(7, "cover", []byte(pngData)); err != nil || path != filepath.Join(grid, "7p.png") {
		t.Fatalf("affiche : %q %v", path, err)
	}
	if path, err := u.PutArt(7, "banner", []byte(jpegData)); err != nil || path != filepath.Join(grid, "7.jpg") {
		t.Fatalf("bannière : %q %v", path, err)
	}
	if path, err := u.PutArt(7, "icon", []byte(pngData)); err != nil || path != filepath.Join(grid, "7_icon.png") {
		t.Fatalf("icône : %q %v", path, err)
	}
	if got := names(t, grid); !slices.Equal(got, []string{"7.jpg", "7.json", "77p.jpg", "7_hero.png", "7_icon.png", "7_logo.png", "7p.png"}) {
		t.Errorf("ancienne extension laissée, ou fichier de trop retiré : %v", got)
	}
	if _, err := u.PutArt(7, "autre", []byte(pngData)); err == nil {
		t.Error("type inconnu accepté")
	}
	if _, err := u.PutArt(7, "cover", []byte("<svg/>")); !errors.Is(err, ErrImage) {
		t.Errorf("format refusé attendu : %v", err)
	}
	// Logo sans position : celle de Steam ROM Manager ; une position déjà réglée est gardée.
	if _, err := u.PutArt(8, "logo", []byte(pngData)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(grid, "8.json")); !strings.Contains(string(b), `"BottomLeft"`) {
		t.Errorf("position du logo : %q", b)
	}
	if _, err := u.PutArt(7, "logo", []byte(pngData)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(grid, "7.json")); string(b) != "avant" {
		t.Error("position du logo écrasée")
	}
	if err := u.RemoveArt(7); err != nil {
		t.Fatal(err)
	}
	if got := names(t, grid); !slices.Equal(got, []string{"77p.jpg", "8.json", "8_logo.png"}) {
		t.Errorf("après retrait : %v", got)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestRunning(t *testing.T) {
	c := fakeSteam(t)
	process(t, c, 10, 1, "bash", []string{"bash"}, nil)
	if c.Running() || c.GameRunning() {
		t.Fatal("Steam fermé")
	}
	process(t, c, 11, 1, "steamwebhelper", []string{"steamwebhelper"}, nil)
	if !c.Running() {
		t.Fatal("un processus de Steam tourne encore")
	}
	process(t, c, 12, 1, "reaper", []string{"/x/reaper", "SteamLaunch", "AppId=5", "--", "/x/jeu"}, nil)
	if !c.GameRunning() {
		t.Fatal("jeu lancé par Steam non vu")
	}
}

func TestSessionRelaunchCommand(t *testing.T) {
	c := fakeSteam(t)
	if _, ok := c.Session(); ok {
		t.Fatal("aucun Steam en cours")
	}
	root := filepath.Join(c.Home, ".local/share/Steam")
	process(t, c, 20, 1, "systemd", []string{"/usr/lib/systemd/systemd", "--user"}, nil)
	process(t, c, 21, 20, "steam.sh", []string{"/bin/bash", root + "/steam.sh", "-gamepadui"}, []string{"DISPLAY=:0", "PATH=/usr/bin"})
	process(t, c, 22, 21, "steam", []string{root + "/ubuntu12_32/steam", "-srt-logger-opened", "-gamepadui"}, []string{"DISPLAY=:0", "LD_LIBRARY_PATH=/rt"})
	s, ok := c.Session()
	if !ok || s.ManagedBy != "" || !reflect.DeepEqual(s.Args, []string{"-gamepadui"}) || !reflect.DeepEqual(s.Env, []string{"DISPLAY=:0", "PATH=/usr/bin"}) || s.PID != 22 {
		t.Fatalf("session : %+v", s)
	}
	// Sans steam.sh au-dessus : arguments et variables de Steam, sans ce que son script y a ajouté.
	if err := os.RemoveAll(filepath.Join(c.Proc, "21")); err != nil {
		t.Fatal(err)
	}
	process(t, c, 22, 20, "steam", []string{root + "/ubuntu12_32/steam", "-srt-logger-opened", "-child-update-ui-socket", "8", "-silent"},
		[]string{"DISPLAY=:0", "LD_LIBRARY_PATH=/rt", "SYSTEM_LD_LIBRARY_PATH=", "PATH=/rt/bin", "SYSTEM_PATH=/usr/bin", "STEAM_RUNTIME=/rt"})
	s, _ = c.Session()
	if !reflect.DeepEqual(s.Args, []string{"-silent"}) || !reflect.DeepEqual(s.Env, []string{"DISPLAY=:0", "PATH=/usr/bin"}) {
		t.Fatalf("session sans script : %+v", s)
	}
	// Lancé par EmulationStation : c'est elle qui le relance, pas l'agent.
	process(t, c, 20, 1, "emulationstatio", []string{"emulationstation"}, nil)
	if s, _ = c.Session(); s.ManagedBy != "EmulationStation" {
		t.Fatalf("lancé par : %q", s.ManagedBy)
	}
}
