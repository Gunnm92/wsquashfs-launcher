package main

// Réglages d'affichage repris de Batocera : FPS_LIMIT, DXVK_HUD, WAYLAND et
// GXVK (jeux 3dfx Glide). ENV= garde le dernier mot sur les variables.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"wsquashfs-launcher/internal/ui"
)

var fpsLimitRe = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)

// readDisplayKeys : FPS_LIMIT, DXVK_HUD et WAYLAND, valeurs inconnues écartées.
func readDisplayKeys() {
	launch.fpsLimit = autorunVar("FPS_LIMIT", "")
	if launch.fpsLimit == "0" {
		launch.fpsLimit = ""
	}
	if launch.fpsLimit != "" && !fpsLimitRe.MatchString(launch.fpsLimit) {
		ui.Warn("FPS_LIMIT=" + launch.fpsLimit + " ignoré : nombre d'images par seconde attendu (60)")
		launch.fpsLimit = ""
	}
	launch.dxvkHud = unquote(autorunVar("DXVK_HUD", ""))
	if launch.dxvkHud == "0" {
		launch.dxvkHud = ""
	}
	launch.wayland = autorunVar("WAYLAND", "")
	switch {
	case launch.wayland != "" && launch.wayland != "0" && launch.wayland != "1":
		ui.Warn("WAYLAND=" + launch.wayland + " ignoré : 1 (Wayland) ou 0 (X11) attendu")
		launch.wayland = ""
	case launch.wayland == "1" && os.Getenv("WAYLAND_DISPLAY") == "":
		ui.Warn("WAYLAND=1 ignoré : pas de session Wayland")
		launch.wayland = ""
	}
}

// applyDisplayEnv : variables posées avant ENV=, qui peut les remplacer.
func applyDisplayEnv() {
	if launch.fpsLimit != "" {
		os.Setenv("VKD3D_FRAME_RATE", launch.fpsLimit)
	}
	if launch.dxvkHud != "" {
		os.Setenv("DXVK_HUD", launch.dxvkHud)
	}
	if launch.wayland != "" && launch.umuRun != "" {
		os.Setenv("PROTON_ENABLE_WAYLAND", launch.wayland)
	}
}

// applyDisplayOverrides : après ENV=, ce qui s'ajoute à DXVK_CONFIG et à
// WINEDLLOVERRIDES. DXVK_FRAME_RATE n'est plus lu par DXVK.
func applyDisplayOverrides() {
	if launch.fpsLimit != "" && !strings.Contains(os.Getenv("DXVK_CONFIG"), "maxFrameRate") {
		addDxvkConfig("dxgi.maxFrameRate = " + launch.fpsLimit + "; d3d9.maxFrameRate = " + launch.fpsLimit)
	}
	if launch.gxvkDir != "" && launch.d7vk == "1" {
		// Certains jeux ne proposent Glide que si DirectDraw annonce une carte 3dfx.
		addDxvkConfig("ddraw.glideCompatibilityMode = True")
	}
	if launch.umuRun != "" {
		return
	}
	switch launch.wayland {
	case "1":
		addDllOverride("winewayland.drv=b;winex11.drv=d")
	case "0":
		addDllOverride("winewayland.drv=d")
	}
}

// addDxvkConfig : ajoute des options à DXVK_CONFIG.
func addDxvkConfig(options string) {
	if cur := os.Getenv("DXVK_CONFIG"); cur != "" {
		options = cur + "; " + options
	}
	os.Setenv("DXVK_CONFIG", options)
}

// displaySummary : réglages d'affichage actifs, pour le récapitulatif.
func displaySummary() []ui.Pair {
	var pairs []ui.Pair
	if launch.gxvkDir != "" {
		pairs = append(pairs, ui.Pair{"GXVK", "activé (3dfx Glide → Vulkan)"})
	}
	if launch.fpsLimit != "" {
		pairs = append(pairs, ui.Pair{"Limite", launch.fpsLimit + " images par seconde (Direct3D)"})
	}
	if launch.dxvkHud != "" {
		pairs = append(pairs, ui.Pair{"Affichage DXVK", launch.dxvkHud})
	}
	switch launch.wayland {
	case "1":
		pairs = append(pairs, ui.Pair{"Affichage", "Wayland"})
	case "0":
		pairs = append(pairs, ui.Pair{"Affichage", "X11"})
	}
	return pairs
}

// ── GXVK ───────────────────────────────────────────────────────────────

// gxvkDlls : les trois versions de Glide, en 32 bits seulement.
var gxvkDlls = []string{"glide.dll", "glide2x.dll", "glide3x.dll"}

// findGxvkDir : GXVK installé par --setup gxvk, "" sinon. Jamais dans /usr :
// le conteneur de Proton ne voit pas ce dossier.
func findGxvkDir() string {
	return findFirstDir("x32/glide2x.dll", os.Getenv("WSQUASHFS_GXVK_DIR"), filepath.Join(os.Getenv("HOME"), ".local/share/wsquashfs/gxvk"))
}

// resolveGxvk : GXVK retenu (launch.gxvkDir) si GXVK=1 et installé.
func resolveGxvk() {
	launch.gxvkDir = ""
	if autorunVar("GXVK", "") != "1" {
		return
	}
	if launch.gxvkDir = findGxvkDir(); launch.gxvkDir == "" {
		ui.Warn("GXVK ignoré : non installé (--setup gxvk)")
	}
}

// installGxvk : retire les liens de GXVK du prefix, puis les repose s'il est
// retenu. Une DLL Glide déjà fournie par le prefix est gardée.
func installGxvk() {
	if launch.gxvkDir != "" && launch.umuRun != "" && !isFile(launch.winePoint+"/system.reg") {
		_ = runWineTool("wineboot", "-u") // Proton crée d'abord le prefix
	}
	sub := "syswow64"
	if launch.wineArch == "win32" {
		sub = "system32"
	}
	dir := launch.winePoint + "/drive_c/windows/" + sub
	for _, n := range gxvkDlls {
		link := dir + "/" + n
		if t, err := os.Readlink(link); err == nil && strings.HasSuffix(t, "/gxvk/x32/"+n) {
			_ = os.Remove(link)
		}
		if launch.gxvkDir == "" {
			continue
		}
		if _, err := os.Lstat(link); err == nil {
			ui.Warn("GXVK : " + n + " du prefix gardée")
			continue
		}
		_ = os.MkdirAll(dir, 0o755)
		_ = os.Symlink(launch.gxvkDir+"/x32/"+n, link)
	}
}
