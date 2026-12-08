package agent

// Matériel de la machine de jeu (champ « hardware » de GET /v1/config, depuis l'agent 13) : cartes
// DRM, DMI, noyau (futex_waitv pour FSYNC) et composants que le lanceur sait poser (dxvk-nvapi,
// couche Reflex). Aucune lecture n'échoue : un fichier absent donne une valeur vide.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	carteDRM          = regexp.MustCompile(`^card([0-9]+)$`)
	connecteurInterne = regexp.MustCompile(`^(card[0-9]+)-(eDP|LVDS)-`)
	noyauVersion      = regexp.MustCompile(`^([0-9]+)\.([0-9]+)`)
)

// gpuMateriel : une carte graphique (card<N> du sous-système DRM).
type gpuMateriel struct {
	Vendor     string `json:"vendor"`
	Device     string `json:"device"`
	Name       string `json:"name"`
	Integrated bool   `json:"integrated"`
}

// machineMateriel : constructeur et modèle (DMI).
type machineMateriel struct {
	Vendor  string `json:"vendor"`
	Product string `json:"product"`
}

// composantsMateriel : composants optionnels que le lanceur pose s'ils sont présents.
type composantsMateriel struct {
	DxvkNvapi bool `json:"dxvk_nvapi"`
	Vkreflex  bool `json:"vkreflex"`
}

// materiel : le champ « hardware » de GET /v1/config.
type materiel struct {
	GPUs       []gpuMateriel      `json:"gpus"`
	Machine    machineMateriel    `json:"machine"`
	Fsync      bool               `json:"fsync"`
	Components composantsMateriel `json:"components"`
}

// materielLire : état matériel de la machine ; jamais d'erreur.
func materielLire() materiel {
	return materiel{
		GPUs:       gpusMateriel(),
		Machine:    machineLire(),
		Fsync:      fsyncPris(),
		Components: composantsLire(),
	}
}

// lireTrim : contenu d'un fichier sans espaces de bord, "" si illisible.
func lireTrim(chemin string) string {
	data, err := os.ReadFile(chemin)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// vendeurGpu : nom du fournisseur d'après son ID PCI.
func vendeurGpu(id string) string {
	switch id {
	case "0x1002":
		return "amd"
	case "0x10de":
		return "nvidia"
	case "0x8086":
		return "intel"
	}
	return "other"
}

// gpusMateriel : une entrée par card<N> ayant device/vendor, triées par numéro, sans doublon
// (même adresse PCI résolue). WSQUASHFS_DRM_SYSFS remplace /sys/class/drm (tests).
func gpusMateriel() []gpuMateriel {
	gpus := []gpuMateriel{}
	racine := os.Getenv("WSQUASHFS_DRM_SYSFS")
	if racine == "" {
		racine = "/sys/class/drm"
	}
	entrees, err := os.ReadDir(racine)
	if err != nil {
		return gpus
	}
	// Connecteurs internes (panneau) : card0-eDP-1, card0-LVDS-1.
	internes := map[string]bool{}
	type carte struct {
		nom string
		num int
	}
	var cartes []carte
	for _, e := range entrees {
		if m := connecteurInterne.FindStringSubmatch(e.Name()); m != nil {
			internes[m[1]] = true
		}
		if m := carteDRM.FindStringSubmatch(e.Name()); m != nil {
			num, _ := strconv.Atoi(m[1])
			cartes = append(cartes, carte{nom: e.Name(), num: num})
		}
	}
	sort.Slice(cartes, func(i, j int) bool { return cartes[i].num < cartes[j].num })

	vus := map[string]bool{}
	for _, c := range cartes {
		dev := filepath.Join(racine, c.nom, "device")
		vendeur := lireTrim(filepath.Join(dev, "vendor"))
		if vendeur == "" {
			continue
		}
		// Adresse PCI : le lien device résolu ; sans résolution, le chemin lui-même.
		cle, err := filepath.EvalSymlinks(dev)
		if err != nil {
			cle = dev
		}
		if vus[cle] {
			continue
		}
		vus[cle] = true
		v := vendeurGpu(vendeur)
		gpus = append(gpus, gpuMateriel{
			Vendor:     v,
			Device:     lireTrim(filepath.Join(dev, "device")),
			Name:       lireTrim(filepath.Join(dev, "product_name")),
			Integrated: internes[c.nom] || v == "intel",
		})
	}
	return gpus
}

// machineLire : sys_vendor et product_name de WSQUASHFS_DMI_SYSFS (/sys/class/dmi/id par défaut).
func machineLire() machineMateriel {
	racine := os.Getenv("WSQUASHFS_DMI_SYSFS")
	if racine == "" {
		racine = "/sys/class/dmi/id"
	}
	return machineMateriel{
		Vendor:  lireTrim(filepath.Join(racine, "sys_vendor")),
		Product: lireTrim(filepath.Join(racine, "product_name")),
	}
}

// fsyncPris : noyau 5.16 ou plus (futex_waitv, FSYNC de Wine). La version vient de
// /proc/sys/kernel/osrelease, ou de WSQUASHFS_OSRELEASE_FILE (tests). Illisible : false.
func fsyncPris() bool {
	chemin := os.Getenv("WSQUASHFS_OSRELEASE_FILE")
	if chemin == "" {
		chemin = "/proc/sys/kernel/osrelease"
	}
	m := noyauVersion.FindStringSubmatch(lireTrim(chemin))
	if m == nil {
		return false
	}
	majeur, err1 := strconv.Atoi(m[1])
	mineur, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return false
	}
	return majeur > 5 || (majeur == 5 && mineur >= 16)
}

// composantsLire : dxvk-nvapi et sa couche Reflex, cherchés comme le lanceur (prefix.go,
// findNvapiDir et resolveVkreflex) : WSQUASHFS_NVAPI_DIR, puis <WSQUASHFS_SYSROOT>/usr/share/
// dxvk-nvapi, puis ~/.local/share/wsquashfs/dxvk-nvapi ; la sonde est x64/nvapi64.dll.
// La couche Reflex est layer/VkLayer_DXVK_NVAPI_reflex.json dans ce dossier.
func composantsLire() composantsMateriel {
	nv := dossierNvapi()
	if nv == "" {
		return composantsMateriel{}
	}
	return composantsMateriel{
		DxvkNvapi: true,
		Vkreflex:  isFile(nv + "/layer/VkLayer_DXVK_NVAPI_reflex.json"),
	}
}

// dossierNvapi : premier dossier dxvk-nvapi contenant la sonde x64/nvapi64.dll, "" sinon.
func dossierNvapi() string {
	dirs := []string{
		os.Getenv("WSQUASHFS_NVAPI_DIR"),
		os.Getenv("WSQUASHFS_SYSROOT") + "/usr/share/dxvk-nvapi",
		filepath.Join(os.Getenv("HOME"), ".local/share/wsquashfs/dxvk-nvapi"),
	}
	for _, d := range dirs {
		if d != "" && isFile(d+"/x64/nvapi64.dll") {
			return d
		}
	}
	return ""
}
