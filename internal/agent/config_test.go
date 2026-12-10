package agent

// Tests des réglages du manager (config.go) : GET /v1/config et PUT /v1/config/{defaults,optiscaler}.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// configFileReply : un fichier de réglages tel que GET /v1/config le rend.
type configFileReply struct {
	Path string  `json:"path"`
	Text string  `json:"text"`
	Sha  *string `json:"sha"`
}

type configGetReply struct {
	GPU struct {
		NVIDIA bool `json:"nvidia"`
		AMD    bool `json:"amd"`
	} `json:"gpu"`
	Defaults   configFileReply `json:"defaults"`
	Optiscaler struct {
		Installed bool            `json:"installed"`
		Version   string          `json:"version"`
		Template  string          `json:"template"`
		Overrides configFileReply `json:"overrides"`
	} `json:"optiscaler"`
	Env      map[string]string `json:"env"`
	Hardware hardwareReply     `json:"hardware"`
}

// hardwareReply : le champ « hardware » de GET /v1/config (depuis l'agent 13).
type hardwareReply struct {
	GPUs []struct {
		Vendor     string `json:"vendor"`
		Device     string `json:"device"`
		Name       string `json:"name"`
		Integrated bool   `json:"integrated"`
	} `json:"gpus"`
	Machine struct {
		Vendor  string `json:"vendor"`
		Product string `json:"product"`
	} `json:"machine"`
	Fsync      bool `json:"fsync"`
	Components struct {
		DxvkNvapi bool `json:"dxvk_nvapi"`
		Vkreflex  bool `json:"vkreflex"`
	} `json:"components"`
}

// gpuAttendue : une carte telle qu'attendue dans hardwareReply.GPUs.
type gpuAttendue = struct {
	Vendor     string `json:"vendor"`
	Device     string `json:"device"`
	Name       string `json:"name"`
	Integrated bool   `json:"integrated"`
}

func shaOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func getConfig(t *testing.T, h http.Handler) configGetReply {
	t.Helper()
	rec := do(h, "GET", "/v1/config", "secret-token", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/config : code %d, %s", rec.Code, rec.Body.String())
	}
	var v configGetReply
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("réponse illisible : %v", err)
	}
	return v
}

func TestConfigGetVide(t *testing.T) {
	_, h, _ := agentFixture(t)
	drm := t.TempDir()
	_ = os.MkdirAll(filepath.Join(drm, "card0", "device"), 0o755)
	_ = os.WriteFile(filepath.Join(drm, "card0", "device", "vendor"), []byte("0x10de\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(drm, "card1", "device"), 0o755)
	_ = os.WriteFile(filepath.Join(drm, "card1", "device", "vendor"), []byte("0x1002\n"), 0o644)
	t.Setenv("WSQUASHFS_DRM_SYSFS", drm)
	t.Setenv("WSQUASHFS_FSR", "1")
	t.Setenv("WSQUASHFS_API_TOKEN", "ne-doit-pas-sortir")
	t.Setenv("WSQUASHFS_DB_PASSWORD", "ne-doit-pas-sortir")
	t.Setenv("WSQUASHFS_SIGNING_KEY", "ne-doit-pas-sortir")
	t.Setenv("WSQUASHFS_CLIENT_SECRET", "ne-doit-pas-sortir")

	v := getConfig(t, h)
	if !v.GPU.NVIDIA || !v.GPU.AMD {
		t.Errorf("cartes : %+v", v.GPU)
	}
	if v.Defaults.Sha != nil || v.Defaults.Text != "" || v.Defaults.Path != filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "wsquashfs", "defaults.autorun") {
		t.Errorf("défauts absents : %+v", v.Defaults)
	}
	if v.Optiscaler.Installed || v.Optiscaler.Version != "" || v.Optiscaler.Template != "" || v.Optiscaler.Overrides.Sha != nil {
		t.Errorf("OptiScaler non installé : %+v", v.Optiscaler)
	}
	if v.Env["WSQUASHFS_FSR"] != "1" {
		t.Errorf("env : %v", v.Env)
	}
	for k := range v.Env {
		if secretNom(k) {
			t.Errorf("variable sensible exposée : %s", k)
		}
	}
}

func TestConfigGetOptiscalerInstalle(t *testing.T) {
	_, h, _ := agentFixture(t)
	base := optiscalerBaseDir()
	_ = os.MkdirAll(base, 0o755)
	_ = os.WriteFile(filepath.Join(base, "OptiScaler.dll"), []byte("dll"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "VERSION"), []byte("0.9.1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "OptiScaler.ini"), []byte("[Dxgi]\nFps=60\n"), 0o644)
	v := getConfig(t, h)
	if !v.Optiscaler.Installed || v.Optiscaler.Version != "0.9.1" || v.Optiscaler.Template != "[Dxgi]\nFps=60\n" {
		t.Errorf("OptiScaler installé : %+v", v.Optiscaler)
	}
}

func TestConfigDefaultsPutEcritEtSupprime(t *testing.T) {
	_, h, _ := agentFixture(t)
	chemin := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "wsquashfs", "defaults.autorun")

	texte := "WSQUASHFS_FSR=1\n# note\n"
	rec := do(h, "PUT", "/v1/config/defaults", "secret-token", `{"text":`+jsonString(texte)+`,"base_sha":null}`)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"sha":"`+shaOf(texte)+`"}`+"\n" {
		t.Fatalf("écriture : %d %s", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(chemin); string(data) != texte {
		t.Fatalf("fichier : %q", data)
	}
	if st, _ := os.Stat(chemin); st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, attendu 0644", st.Mode().Perm())
	}
	if v := getConfig(t, h); v.Defaults.Sha == nil || *v.Defaults.Sha != shaOf(texte) {
		t.Errorf("GET après écriture : %+v", v.Defaults)
	}

	// Empreinte périmée : 409, rien n'est écrit.
	rec = do(h, "PUT", "/v1/config/defaults", "secret-token", `{"text":"FSR=0\n","base_sha":null}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("base_sha absent alors que le fichier existe : code %d", rec.Code)
	}
	// Bonne empreinte : écrit.
	nouveau := "FSR=0\n"
	rec = do(h, "PUT", "/v1/config/defaults", "secret-token", `{"text":`+jsonString(nouveau)+`,"base_sha":"`+shaOf(texte)+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("remplacement : %d %s", rec.Code, rec.Body.String())
	}

	// Texte vide : fichier supprimé, sha à null.
	rec = do(h, "PUT", "/v1/config/defaults", "secret-token", `{"text":" \n ","base_sha":"`+shaOf(nouveau)+`"}`)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"sha\":null}\n" {
		t.Fatalf("suppression : %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(chemin); !os.IsNotExist(err) {
		t.Errorf("fichier encore présent après suppression : %v", err)
	}
	// Déjà absent : suppression sans erreur si la base concorde.
	rec = do(h, "PUT", "/v1/config/defaults", "secret-token", `{"text":"","base_sha":null}`)
	if rec.Code != http.StatusOK {
		t.Errorf("suppression d'un fichier absent : %d %s", rec.Code, rec.Body.String())
	}
}

func TestConfigOptiscalerPutEcrit(t *testing.T) {
	_, h, _ := agentFixture(t)
	chemin := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "wsquashfs", "optiscaler.ini")
	texte := "[Dxgi]\nFps = 60\n; commentaire\nNouvelle.cle=1\n"
	rec := do(h, "PUT", "/v1/config/optiscaler", "secret-token", `{"text":`+jsonString(texte)+`,"base_sha":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("écriture : %d %s", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(chemin); string(data) != texte {
		t.Errorf("fichier : %q", data)
	}
	if v := getConfig(t, h); v.Optiscaler.Overrides.Sha == nil || *v.Optiscaler.Overrides.Sha != shaOf(texte) {
		t.Errorf("GET : %+v", v.Optiscaler.Overrides)
	}
}

func TestConfigPutRefuse(t *testing.T) {
	_, h, _ := agentFixture(t)
	chemin := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "wsquashfs", "defaults.autorun")
	cas := []struct {
		nom, route, corps, detail string
		code                      int
	}{
		{"ligne de forme inconnue", "defaults", `{"text":"CLE SANS EGAL\n","base_sha":null}`, "ligne 1", 422},
		{"numéro de ligne", "defaults", `{"text":"# ok\nFSR=1\n\n1BAD=2\n","base_sha":null}`, "ligne 4", 422},
		{"octet NUL", "defaults", `{"text":"FSR=1\u0000\n","base_sha":null}`, "NUL", 422},
		{"plus de 64 Kio", "defaults", `{"text":` + jsonString(strings.Repeat("A=1\n", 16400)) + `,"base_sha":null}`, "64 Kio", 422},
		{"section OptiScaler invalide", "optiscaler", `{"text":"[Dxgi]\nFps = 60\nbizarre\n","base_sha":null}`, "ligne 3", 422},
		{"JSON invalide", "defaults", `pas du json`, "requête illisible", 400},
		{"text absent", "defaults", `{"base_sha":null}`, "requête illisible", 400},
		{"corps trop grand", "defaults", `{"text":` + jsonString(strings.Repeat("x", 600<<10)) + `,"base_sha":null}`, "", 413},
	}
	for _, c := range cas {
		rec := do(h, "PUT", "/v1/config/"+c.route, "secret-token", c.corps)
		if rec.Code != c.code {
			t.Errorf("%s : code %d, attendu %d : %s", c.nom, rec.Code, c.code, rec.Body.String())
			continue
		}
		if c.detail != "" && !strings.Contains(detailOf(t, rec), c.detail) {
			t.Errorf("%s : détail %q, attendu %q", c.nom, detailOf(t, rec), c.detail)
		}
	}
	if _, err := os.Stat(chemin); !os.IsNotExist(err) {
		t.Errorf("une écriture refusée a créé le fichier")
	}
}

// jsonString : une chaîne JSON (guillemets et échappements compris).
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ecrireFixture : écrit un fichier de test, dossiers créés au besoin.
func ecrireFixture(t *testing.T, chemin, contenu string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(chemin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chemin, []byte(contenu), 0o644); err != nil {
		t.Fatal(err)
	}
}

// drmCarte : card<num>/device (vendor, device, product_name si non vide) et connecteurs
// (dossiers card<num>-<nom>, par exemple eDP-1).
func drmCarte(t *testing.T, racine string, num int, vendeur, device, produit string, connecteurs ...string) {
	t.Helper()
	dev := filepath.Join(racine, fmt.Sprintf("card%d", num), "device")
	ecrireFixture(t, filepath.Join(dev, "vendor"), vendeur+"\n")
	ecrireFixture(t, filepath.Join(dev, "device"), device+"\n")
	if produit != "" {
		ecrireFixture(t, filepath.Join(dev, "product_name"), produit+"\n")
	}
	for _, c := range connecteurs {
		if err := os.MkdirAll(filepath.Join(racine, fmt.Sprintf("card%d-%s", num, c)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigGetHardware(t *testing.T) {
	cas := []struct {
		nom    string
		cartes func(t *testing.T, drm string)
		dmi    [2]string // sys_vendor, product_name
		noyau  string
		gpus   []gpuAttendue
		fsync  bool
	}{
		{
			nom: "Steam Deck OLED",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 0, "0x1002", "0x1435", "", "eDP-1")
			},
			dmi:   [2]string{"Valve", "Galileo"},
			noyau: "6.5.0-valve22",
			gpus:  []gpuAttendue{{Vendor: "amd", Device: "0x1435", Integrated: true}},
			fsync: true,
		},
		{
			nom: "bureau RX 9070",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 0, "0x1002", "0x7550", "")
			},
			dmi:   [2]string{"ASUSTeK COMPUTER INC.", "ROG STRIX"},
			noyau: "6.8.0-45-generic",
			gpus:  []gpuAttendue{{Vendor: "amd", Device: "0x7550"}},
			fsync: true,
		},
		{
			nom: "GTX 1080 sur noyau 5.15",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 0, "0x10de", "0x1b80", "GP104 [GeForce GTX 1080]")
			},
			noyau: "5.15.0",
			gpus:  []gpuAttendue{{Vendor: "nvidia", Device: "0x1b80", Name: "GP104 [GeForce GTX 1080]"}},
			fsync: false,
		},
		{
			nom: "portable hybride",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 1, "0x10de", "0x2520", "", "DP-2")
				drmCarte(t, drm, 0, "0x1002", "0x15bf", "", "eDP-1")
			},
			noyau: "6.1.0",
			gpus: []gpuAttendue{
				{Vendor: "amd", Device: "0x15bf", Integrated: true},
				{Vendor: "nvidia", Device: "0x2520"},
			},
			fsync: true,
		},
		{
			nom: "Intel",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 0, "0x8086", "0x9a49", "")
			},
			noyau: "6.1.0",
			gpus:  []gpuAttendue{{Vendor: "intel", Device: "0x9a49", Integrated: true}},
			fsync: true,
		},
		{
			nom: "fournisseur inconnu",
			cartes: func(t *testing.T, drm string) {
				drmCarte(t, drm, 0, "0x1234", "0x0001", "")
			},
			noyau: "6.1.0",
			gpus:  []gpuAttendue{{Vendor: "other", Device: "0x0001"}},
			fsync: true,
		},
		{
			nom:    "racines vides",
			cartes: func(t *testing.T, drm string) {},
			gpus:   []gpuAttendue{},
		},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			_, h, _ := agentFixture(t)
			drm := t.TempDir()
			c.cartes(t, drm)
			dmi := t.TempDir()
			if c.dmi[0] != "" {
				ecrireFixture(t, filepath.Join(dmi, "sys_vendor"), c.dmi[0]+"\n")
			}
			if c.dmi[1] != "" {
				ecrireFixture(t, filepath.Join(dmi, "product_name"), c.dmi[1]+"\n")
			}
			osr := filepath.Join(t.TempDir(), "osrelease")
			ecrireFixture(t, osr, c.noyau+"\n")
			t.Setenv("WSQUASHFS_DRM_SYSFS", drm)
			t.Setenv("WSQUASHFS_DMI_SYSFS", dmi)
			t.Setenv("WSQUASHFS_OSRELEASE_FILE", osr)
			t.Setenv("WSQUASHFS_SYSROOT", t.TempDir())
			t.Setenv("WSQUASHFS_NVAPI_DIR", "")

			hw := getConfig(t, h).Hardware
			if hw.GPUs == nil {
				t.Fatal("gpus : null au lieu de []")
			}
			if !reflect.DeepEqual(hw.GPUs, c.gpus) {
				t.Errorf("gpus : %+v, attendu %+v", hw.GPUs, c.gpus)
			}
			if hw.Machine.Vendor != c.dmi[0] || hw.Machine.Product != c.dmi[1] {
				t.Errorf("machine : %+v, attendu %v", hw.Machine, c.dmi)
			}
			if hw.Fsync != c.fsync {
				t.Errorf("fsync : %v, attendu %v", hw.Fsync, c.fsync)
			}
		})
	}
}

func TestConfigGetHardwareDoublonPCI(t *testing.T) {
	_, h, _ := agentFixture(t)
	drm := t.TempDir()
	drmCarte(t, drm, 0, "0x1002", "0x7550", "")
	// card1 désigne le même périphérique PCI que card0 : une seule entrée.
	if err := os.MkdirAll(filepath.Join(drm, "card1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(drm, "card0", "device"), filepath.Join(drm, "card1", "device")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WSQUASHFS_DRM_SYSFS", drm)
	t.Setenv("WSQUASHFS_DMI_SYSFS", t.TempDir())
	t.Setenv("WSQUASHFS_OSRELEASE_FILE", filepath.Join(t.TempDir(), "absent"))
	t.Setenv("WSQUASHFS_NVAPI_DIR", "")

	hw := getConfig(t, h).Hardware
	if want := []gpuAttendue{{Vendor: "amd", Device: "0x7550"}}; !reflect.DeepEqual(hw.GPUs, want) {
		t.Errorf("gpus : %+v, attendu %+v", hw.GPUs, want)
	}
	if hw.Fsync {
		t.Error("noyau illisible : fsync attendu à false")
	}
}

func TestConfigGetHardwareComposants(t *testing.T) {
	cas := []struct {
		nom      string
		dans     string // "nvapi" : WSQUASHFS_NVAPI_DIR ; "sysroot" : <sysroot>/usr/share/dxvk-nvapi
		fichiers []string
		want     [2]bool // dxvk_nvapi, vkreflex
	}{
		{nom: "aucun", dans: "nvapi", want: [2]bool{false, false}},
		{nom: "dxvk-nvapi seul", dans: "nvapi", fichiers: []string{"x64/nvapi64.dll"}, want: [2]bool{true, false}},
		{nom: "dxvk-nvapi et couche Reflex", dans: "nvapi", fichiers: []string{"x64/nvapi64.dll", "layer/VkLayer_DXVK_NVAPI_reflex.json"}, want: [2]bool{true, true}},
		{nom: "emplacement système", dans: "sysroot", fichiers: []string{"x64/nvapi64.dll", "layer/VkLayer_DXVK_NVAPI_reflex.json"}, want: [2]bool{true, true}},
		{nom: "DLL sans la sonde", dans: "nvapi", fichiers: []string{"x32/nvapi.dll"}, want: [2]bool{false, false}},
	}
	for _, c := range cas {
		t.Run(c.nom, func(t *testing.T) {
			_, h, _ := agentFixture(t)
			sysroot := t.TempDir()
			dir := t.TempDir()
			if c.dans == "sysroot" {
				dir = filepath.Join(sysroot, "usr", "share", "dxvk-nvapi")
			}
			for _, f := range c.fichiers {
				ecrireFixture(t, filepath.Join(dir, f), "x")
			}
			t.Setenv("WSQUASHFS_DRM_SYSFS", t.TempDir())
			t.Setenv("WSQUASHFS_DMI_SYSFS", t.TempDir())
			t.Setenv("WSQUASHFS_OSRELEASE_FILE", filepath.Join(t.TempDir(), "absent"))
			t.Setenv("WSQUASHFS_SYSROOT", sysroot)
			t.Setenv("WSQUASHFS_NVAPI_DIR", "")
			if c.dans == "nvapi" {
				t.Setenv("WSQUASHFS_NVAPI_DIR", dir)
			}

			comp := getConfig(t, h).Hardware.Components
			if got := [2]bool{comp.DxvkNvapi, comp.Vkreflex}; got != c.want {
				t.Errorf("composants (dxvk_nvapi, vkreflex) : %v, attendu %v", got, c.want)
			}
		})
	}
}

func TestFsyncNoyau(t *testing.T) {
	cas := map[string]bool{
		"6.5.0-valve22":  true,
		"5.16.0":         true,
		"5.15.9":         false,
		"5.15.0\n":       false,
		"4.19.0":         false,
		"6.1":            true,
		"":               false,
		"n'importe quoi": false,
	}
	for noyau, want := range cas {
		t.Run(noyau, func(t *testing.T) {
			osr := filepath.Join(t.TempDir(), "osrelease")
			ecrireFixture(t, osr, noyau)
			t.Setenv("WSQUASHFS_OSRELEASE_FILE", osr)
			if got := fsyncPris(); got != want {
				t.Errorf("fsyncPris(%q) = %v, attendu %v", noyau, got, want)
			}
		})
	}
}

// TestConfigDefaultsPutRefuseLesCommandes : une machine associée n'écrit pas de commande (PRE, ATTACH,
// CMD), exécutée au lancement suivant ; le fichier n'est pas créé.
func TestConfigDefaultsPutRefuseLesCommandes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, ligne := range []string{"PRE=touch /tmp/x", "  ATTACH=sh x", "ATTACH_PROCESS=jeu.exe", "CMD=autre.exe"} {
		err := configValider("FSR=1\n"+ligne+"\n", defaultsFichier())
		if err == nil || !strings.Contains(err.Error(), "ligne 2") {
			t.Errorf("%q : %v, attendu un refus de la ligne 2", ligne, err)
		}
	}
	for _, ligne := range []string{"# PRE=exemple", "ENV=A=1", "PREFIXE=1"} {
		if err := configValider(ligne, defaultsFichier()); err != nil {
			t.Errorf("%q refusé : %v", ligne, err)
		}
	}
}
