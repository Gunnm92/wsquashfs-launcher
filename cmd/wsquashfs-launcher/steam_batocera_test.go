package main

// Comportements alignés sur Steam et Batocera (10/12) : dossiers du profil,
// numéro Steam, guillemets de ENV=, limite d'images, Glide, Wayland.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// keepState : état du lancement et variables remis en place après le test.
func keepState(t *testing.T, vars ...string) {
	t.Helper()
	saved, savedLayers := launch, layers
	t.Cleanup(func() { launch, layers = saved, savedLayers })
	for _, v := range vars {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProfileLinksToHomeBecomeFolders(t *testing.T) {
	keepState(t, "WSQUASHFS_BATOCERA_SAVES")
	root := t.TempDir()
	saves := filepath.Join(root, "roms-saves")
	t.Setenv("WSQUASHFS_BATOCERA_SAVES", saves)
	launch.gameName = "Jeu"
	launch.winePoint = filepath.Join(root, "pfx")
	user := launch.winePoint + "/drive_c/users/arcade"
	writeFile(t, root+"/home/Documents/a.sav", "du HOME")
	writeFile(t, saves+"/Jeu/b.sav", "savedir")
	writeFile(t, user+"/AppData/Roaming/x", "x")
	link := func(target, p string) {
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	link(root+"/home/Documents", user+"/Documents")
	link(root+"/absent", user+"/Desktop")
	link("./AppData/Roaming", user+"/Application Data")
	link(saves+"/Jeu", user+"/Saved Games")
	link(user+"/AppData", user+"/Dans le prefix")
	link("/userdata/saves/x", user+"/AppData/Roaming/vieux")
	link(root+"/home", user+"/AppData/Roaming/choisi")

	fixProfileLinks()

	for _, d := range []string{"Documents", "Desktop", "AppData/Roaming/vieux"} {
		if st, err := os.Lstat(user + "/" + d); err != nil || !st.IsDir() {
			t.Errorf("%s : vrai dossier attendu (%v)", d, err)
		}
	}
	for _, d := range []string{"Application Data", "Saved Games", "Dans le prefix", "AppData/Roaming/choisi"} {
		if st, err := os.Lstat(user + "/" + d); err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s : lien à garder (%v)", d, err)
		}
	}
	if b, _ := os.ReadFile(root + "/home/Documents/a.sav"); string(b) != "du HOME" {
		t.Error("le dossier du HOME a été touché")
	}
}

func TestSplitEnv(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"A=1  B=2", []string{"A=1", "B=2"}},
		{`DXVK_CONFIG="dxgi.maxFrameRate = 60; a = b" A=1`, []string{`DXVK_CONFIG="dxgi.maxFrameRate = 60; a = b"`, "A=1"}},
		{`A='x y' -B`, []string{`A='x y'`, "-B"}},
		{`A=L'eau B=2`, []string{"A=L'eau", "B=2"}},
		{`W=winmm=n,b;x.exe=d P=C:\a`, []string{"W=winmm=n,b;x.exe=d", `P=C:\a`}},
		{"", nil},
	}
	for _, c := range cases {
		if got := splitEnv(c.in); !slices.Equal(got, c.want) {
			t.Errorf("splitEnv(%q) = %q ; attendu %q", c.in, got, c.want)
		}
	}
}

func TestQuotedEnvAcrossLayers(t *testing.T) {
	keepState(t, "WSQ_A", "WSQ_B", "WSQ_C")
	layers = newLayerState()
	readLayer("dossier", `ENV=WSQ_A="un deux" WSQ_B=x`)
	readLayer("image", `ENV=WSQ_C='trois quatre' -WSQ_B`)
	applyWineEnv(autorunVar("ENV", ""))
	for k, want := range map[string]string{"WSQ_A": "un deux", "WSQ_B": "", "WSQ_C": "trois quatre"} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q ; attendu %q", k, got, want)
		}
	}
}

func TestSteamAppID(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"à côté de l'exécutable", map[string]string{"bin/steam_appid.txt": "2322010\r\n"}, "2322010"},
		{"émulateur Steam", map[string]string{"steam_settings/steam_appid.txt": "601150 "}, "601150"},
		{"proche prioritaire", map[string]string{"bin/steam_appid.txt": "12", "tools/steam_appid.txt": "34"}, "12"},
		{"ailleurs, unanime", map[string]string{"E/a/steam_appid.txt": "56", "F/Steam_AppID.txt": "56"}, "56"},
		{"ailleurs, contradictoire", map[string]string{"E/steam_appid.txt": "56", "F/steam_appid.txt": "78"}, ""},
		{"Spacewar", map[string]string{"bin/steam_appid.txt": "480", "E/steam_appid.txt": "90"}, "90"},
		{"illisible", map[string]string{"bin/steam_appid.txt": "abc"}, ""},
		{"absent", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			game := t.TempDir()
			writeFile(t, game+"/bin/Game.exe", "")
			for f, s := range c.files {
				writeFile(t, game+"/"+f, s)
			}
			if got := steamAppID(game, game+"/bin/Game.exe"); got != c.want {
				t.Errorf("steamAppID = %q ; attendu %q", got, c.want)
			}
		})
	}
}

func TestUmuGameID(t *testing.T) {
	proton := t.TempDir()
	writeFile(t, proton+"/protonfixes/gamefixes-steam/2322010.py", "")
	for id, want := range map[string]string{"": "umu-default", "2322010": "2322010", "601150": "umu-601150"} {
		if got := umuGameID(proton, id); got != want {
			t.Errorf("umuGameID(%q) = %q ; attendu %q", id, got, want)
		}
	}
}

// UMU-Proton 11.0-2e : protonfixes lit split_id[1] dès que len(split_id) > 0 et
// plante sur un numéro seul (FF VII Rebirth, 21/12) → umu-<numéro>, le jeu démarre.
func TestUmuGameIDBrokenProtonfixes(t *testing.T) {
	proton := t.TempDir()
	writeFile(t, proton+"/protonfixes/gamefixes-steam/2909400.py", "")
	writeFile(t, proton+"/protonfixes/fix.py",
		"    split_id = game_id.split('-')\n    maybe_steam_id = split_id[1] if len(split_id) > 0 else None\n")
	if got := umuGameID(proton, "2909400"); got != "umu-2909400" {
		t.Errorf("protonfixes cassé : %q ; attendu umu-2909400", got)
	}
	writeFile(t, proton+"/protonfixes/fix.py",
		"    maybe_steam_id = split_id[1] if len(split_id) > 1 else None\n")
	if got := umuGameID(proton, "2909400"); got != "2909400" {
		t.Errorf("protonfixes corrigé : %q ; attendu le numéro seul", got)
	}
}

func TestDisplayKeys(t *testing.T) {
	vars := []string{"DXVK_CONFIG", "VKD3D_FRAME_RATE", "DXVK_HUD", "PROTON_ENABLE_WAYLAND", "WINEDLLOVERRIDES", "WAYLAND_DISPLAY"}
	cases := []struct {
		name                    string
		keys                    []string
		umu, session, gxvk      bool
		config, rate, hud, pWay string
		overrides               string
	}{
		{name: "rien", session: true},
		{name: "limite", keys: []string{"FPS_LIMIT=60", "DXVK_HUD=fps,gpuload"},
			config: "dxgi.maxFrameRate = 60; d3d9.maxFrameRate = 60", rate: "60", hud: "fps,gpuload"},
		{name: "limite invalide", keys: []string{"FPS_LIMIT=vite", "DXVK_HUD=0"}},
		{name: "s'ajoute à ENV", keys: []string{"FPS_LIMIT=30", `ENV=DXVK_CONFIG="a = b" DXVK_HUD=full`, "DXVK_HUD=1"},
			config: "a = b; dxgi.maxFrameRate = 30; d3d9.maxFrameRate = 30", rate: "30", hud: "full"},
		{name: "limite de ENV gardée", keys: []string{"FPS_LIMIT=30", `ENV=DXVK_CONFIG="dxgi.maxFrameRate = 90" VKD3D_FRAME_RATE=90`},
			config: "dxgi.maxFrameRate = 90", rate: "90"},
		{name: "Wine, Wayland", keys: []string{"WAYLAND=1"}, session: true, overrides: "winewayland.drv=b;winex11.drv=d"},
		{name: "Wine, X11", keys: []string{"WAYLAND=0"}, session: true, overrides: "winewayland.drv=d"},
		{name: "Wayland sans session", keys: []string{"WAYLAND=1"}},
		{name: "Proton, Wayland", keys: []string{"WAYLAND=1"}, umu: true, session: true, pWay: "1"},
		{name: "Proton, X11", keys: []string{"WAYLAND=0"}, umu: true, session: true, pWay: "0"},
		{name: "ENV prioritaire", keys: []string{"WAYLAND=1", "ENV=PROTON_ENABLE_WAYLAND=0"}, umu: true, session: true, pWay: "0"},
		{name: "Glide et d7vk", gxvk: true, config: "ddraw.glideCompatibilityMode = True"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			keepState(t, vars...)
			if c.session {
				t.Setenv("WAYLAND_DISPLAY", "wayland-9")
			}
			layers = newLayerState()
			readLayer("image", strings.Join(c.keys, "\n"))
			launch.umuRun = ""
			if c.umu {
				launch.umuRun = "umu-run"
			}
			launch.d7vk, launch.gxvkDir = "1", ""
			if c.gxvk {
				launch.gxvkDir = "/gxvk"
			}
			readDisplayKeys()
			applyDisplayEnv()
			applyWineEnv(autorunVar("ENV", ""))
			applyDisplayOverrides()
			for k, want := range map[string]string{"DXVK_CONFIG": c.config, "VKD3D_FRAME_RATE": c.rate, "DXVK_HUD": c.hud,
				"PROTON_ENABLE_WAYLAND": c.pWay, "WINEDLLOVERRIDES": c.overrides} {
				if got := os.Getenv(k); got != want {
					t.Errorf("%s = %q ; attendu %q", k, got, want)
				}
			}
		})
	}
}

func TestInstallGxvk(t *testing.T) {
	keepState(t)
	root := t.TempDir()
	for _, n := range gxvkDlls {
		writeFile(t, root+"/gxvk/x32/"+n, n)
	}
	target := root + "/pfx"
	launch.winePoint, launch.wineArch, launch.gxvkDir = target, "win64", root+"/gxvk"
	dir := target + "/drive_c/windows/syswow64"
	writeFile(t, dir+"/glide3x.dll", "du jeu")
	installGxvk()
	if l, _ := os.Readlink(dir + "/glide2x.dll"); l != root+"/gxvk/x32/glide2x.dll" {
		t.Errorf("glide2x.dll non lié : %q", l)
	}
	if b, _ := os.ReadFile(dir + "/glide3x.dll"); string(b) != "du jeu" {
		t.Error("glide3x.dll du prefix remplacé")
	}
	launch.gxvkDir = ""
	installGxvk()
	if _, err := os.Lstat(dir + "/glide2x.dll"); err == nil {
		t.Error("glide2x.dll : lien gardé alors que GXVK est désactivé")
	}
	if !isFile(dir + "/glide3x.dll") {
		t.Error("glide3x.dll du prefix supprimé")
	}
	launch.wineArch, launch.gxvkDir = "win32", root+"/gxvk"
	installGxvk()
	if _, err := os.Lstat(target + "/drive_c/windows/system32/glide.dll"); err != nil {
		t.Error("prefix win32 : glide.dll attendu dans system32")
	}
}
