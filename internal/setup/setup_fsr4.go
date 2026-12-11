package setup

// FSR4 pour les jeux lancés avec Wine : amdxcffx64.dll, DLL du pilote AMD. Proton n'en a pas besoin,
// il télécharge la sienne au lancement (protonfixes, upscalers.py) ; même source et même cache ici.

import (
	"crypto/md5" //nolint:gosec // seule empreinte publiée par la source
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"wsquashfs-launcher/internal/download"
	"wsquashfs-launcher/internal/ui"
)

const fsr4Source = "https://loathingkernel.github.io/proton-upscalers/"

// fsr4ArchiveRe : amdxcffx64_v<version>_<MD5 de la DLL>.xz
var fsr4ArchiveRe = regexp.MustCompile(`^amdxcffx64_v([0-9][0-9.]*)_([0-9A-Fa-f]{32})\.xz$`)

// protonUpscalers : cache des DLL téléchargées par Proton.
func protonUpscalers() string {
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(os.Getenv("HOME"), ".cache")
	}
	return filepath.Join(cache, "protonfixes/upscalers")
}

// fsr4Latest : archive de la dernière version publiée, "" si la source est injoignable.
func fsr4Latest() string {
	body, err := download.Bytes(fsr4Source + "manifest.json")
	if err != nil {
		return ""
	}
	var manifest struct {
		Drv []struct {
			URL string `json:"download_url"`
			Dev bool   `json:"is_dev_file"`
		} `json:"fsr_40_drv"`
	}
	if json.Unmarshal(body, &manifest) != nil {
		return ""
	}
	latest := ""
	for _, d := range manifest.Drv {
		if name := path.Base(d.URL); !d.Dev && fsr4ArchiveRe.MatchString(name) {
			latest = name
		}
	}
	return latest
}

// downloadFsr4 : dernière amdxcffx64.dll dans fsr4Dir (archive déjà prise par Proton, sinon
// téléchargée), empreinte vérifiée. Déjà à jour, ou source injoignable : la version installée reste.
func downloadFsr4() bool {
	dst := filepath.Join(fsr4Dir, "amdxcffx64.dll")
	data, _ := os.ReadFile(filepath.Join(fsr4Dir, "VERSION"))
	installed := strings.TrimSpace(string(data))
	name := fsr4Latest()
	if name == "" {
		if isFile(dst) {
			setupKeep(strings.TrimSpace("FSR4 "+installed) + " : " + dst)
			return true
		}
		cached, _ := filepath.Glob(filepath.Join(protonUpscalers(), "amdxcffx64_v*.xz"))
		for _, c := range cached {
			if fsr4ArchiveRe.MatchString(filepath.Base(c)) {
				name = filepath.Base(c)
			}
		}
		if name == "" {
			setupFail("FSR4 : source injoignable", fsr4Source)
			return false
		}
	}
	m := fsr4ArchiveRe.FindStringSubmatch(name)
	version, sum := m[1], m[2]
	if isFile(dst) && installed == version {
		setupHave("FSR4 " + version + " : " + dst)
		return true
	}
	tmp, err := mkTempDir()
	if err != nil {
		return false
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(protonUpscalers(), name)
	if !isFile(archive) {
		archive = filepath.Join(tmp, name)
		if fetch(fsr4Source+name, archive, "FSR4 "+version) != nil {
			setupFail("FSR4 : téléchargement échoué")
			return false
		}
	}
	if dryRun {
		setupDone("FSR4 " + version + " : " + doneWord())
		return true
	}
	if err := unpackFsr4(archive, dst, sum); err != nil {
		setupFail("FSR4 : installation échouée", err.Error())
		return false
	}
	_ = os.WriteFile(filepath.Join(fsr4Dir, "VERSION"), []byte(version+"\n"), 0o644)
	setupDone("FSR4 " + version + " installé : " + dst)
	return true
}

// unpackFsr4 : archive .xz → dst, remplacé seulement si l'empreinte est la bonne.
func unpackFsr4(archive, dst, sum string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	part := dst + ".part"
	defer os.Remove(part)
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	h := md5.New() //nolint:gosec // seule empreinte publiée par la source
	cmd := exec.Command("xz", "-dc", archive)
	cmd.Stdout = io.MultiWriter(out, h)
	err = cmd.Run()
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		return errors.New("empreinte différente : " + got)
	}
	return os.Rename(part, dst)
}

// checkFsr4 : étape AMD de l'installation complète.
func checkFsr4() {
	for _, dll := range []string{"/usr/share/fsr4/amdxcffx64.dll", filepath.Join(fsr4Dir, "amdxcffx64.dll")} {
		if isFile(dll) {
			setupHave("FSR4 (jeux sous Wine) : "+dll, "mise à jour : --setup fsr4")
			return
		}
	}
	ui.Note("FSR4 : Proton s'en charge seul (il télécharge sa DLL au premier lancement). Une copie",
		"n'est utile qu'aux jeux lancés avec Wine, avec FSR4=1, sur une carte RDNA 3 ou plus récente.")
	if !askYesNo("Installer FSR4 pour Wine (~14 Mo) ?", false) {
		setupSkip("Ignoré : FSR4 reste disponible sous Proton")
		return
	}
	downloadFsr4()
}
