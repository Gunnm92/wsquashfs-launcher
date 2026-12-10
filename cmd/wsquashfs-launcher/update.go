package main

// Commande --update : mise à jour du lanceur depuis GitHub (empreinte SHA-256 et en-tête ELF).

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"wsquashfs-launcher/internal/download"
	"wsquashfs-launcher/internal/filetree"
	"wsquashfs-launcher/internal/ui"
)

// ── --update ───────────────────────────────────────────────────────────

// updateRepo : dépôt GitHub du lanceur ; chaque release contient le binaire et wsquashfs-launcher.sha256
// (.github/workflows/ci.yml).
const updateRepo = "Gunnm92/wsquashfs-launcher"

var releaseTagRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// updateBase : base des téléchargements de --update, la dernière release. Son nom est demandé à l'API :
// binaire et empreinte viennent ainsi de la même release, même si une autre paraît entre les deux
// téléchargements. API injoignable (limite de requêtes) : redirection « latest » de GitHub.
// WSQUASHFS_UPDATE_URL remplace le tout (tests, miroir).
func updateBase() string {
	if v := os.Getenv("WSQUASHFS_UPDATE_URL"); v != "" {
		return v
	}
	releases := "https://github.com/" + updateRepo + "/releases/"
	var rel struct {
		Tag string `json:"tag_name"`
	}
	body, err := download.Bytes("https://api.github.com/repos/" + updateRepo + "/releases/latest")
	if err == nil && json.Unmarshal(body, &rel) == nil && releaseTagRe.MatchString(rel.Tag) {
		return releases + "download/" + rel.Tag
	}
	return releases + "latest/download"
}

// launcherBuild : version du lanceur en cours, c'est-à-dire le début de l'empreinte SHA-256 du
// binaire (la même que celle que publie wsquashfs-launcher.sha256). « inconnue » si illisible.
func launcherBuild() string {
	self, err := os.Executable()
	if err != nil {
		return "inconnue"
	}
	cur, err := download.SHA256(self)
	if err != nil {
		return "inconnue"
	}
	return shortBuild(cur)
}

// shortBuild : 12 premiers caractères d'une empreinte, de quoi la comparer à l'œil.
func shortBuild(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// cmdUpdate : met à jour le lanceur depuis GitHub. Le binaire publié
// s'accompagne de wsquashfs-launcher.sha256 (make build) : déjà identique,
// rien n'est téléchargé ; sinon le fichier téléchargé doit avoir cette
// empreinte et un en-tête ELF avant de remplacer le lanceur.
func cmdUpdate() int {
	base := updateBase()
	self, err := os.Executable()
	if err != nil {
		return fail("chemin du lanceur inconnu")
	}
	sum, err := download.Bytes(base + "/wsquashfs-launcher.sha256")
	want := ""
	if fields := strings.Fields(string(sum)); err == nil && len(fields) > 0 {
		want = strings.ToLower(fields[0])
	}
	if len(want) != 64 || strings.Trim(want, "0123456789abcdef") != "" {
		return fail("somme de contrôle du lanceur introuvable sur " + base + " : rien n'a été modifié")
	}
	cur, curErr := download.SHA256(self)
	if curErr != nil {
		cur = ""
	}
	ui.KV(0, ui.Pair{"Version installée", shortBuild(cur)}, ui.Pair{"Version distribuée", shortBuild(want)})
	if cur == want {
		ui.StatusLine(ui.OK, "Lanceur déjà à jour : "+self)
		return 0
	}
	tmp, err := os.MkdirTemp("", "wsq-update.")
	if err != nil {
		return fail("dossier temporaire impossible")
	}
	defer os.RemoveAll(tmp)
	ui.StatusLine(ui.Info, "Téléchargement depuis "+base+" ...")
	fresh := tmp + "/wsquashfs-launcher"
	if err := download.File(base+"/wsquashfs-launcher", fresh); err != nil {
		return fail("téléchargement du lanceur impossible")
	}
	if got, err := download.SHA256(fresh); err != nil || got != want {
		return fail("somme de contrôle du lanceur téléchargé incorrecte : rien n'a été modifié")
	}
	data, _ := os.ReadFile(fresh)
	if !bytes.HasPrefix(data, []byte("\x7fELF")) {
		return fail("lanceur téléchargé invalide : rien n'a été modifié")
	}
	if err := os.Chmod(fresh, 0o755); err != nil {
		return fail("droits du lanceur téléchargé impossibles")
	}
	// /tmp peut être un autre système de fichiers : rename échouerait. Copie à
	// côté du lanceur, puis renommage (le lanceur en cours garde son fichier).
	if err := filetree.CopyFile(fresh, self+".new", 0o755); err != nil {
		os.Remove(self + ".new")
		return fail("remplacement du lanceur impossible : " + err.Error())
	}
	if err := os.Rename(self+".new", self); err != nil {
		os.Remove(self + ".new")
		return fail("remplacement du lanceur impossible : " + err.Error())
	}
	ui.StatusLine(ui.OK, "Lanceur mis à jour : "+self+" (version "+shortBuild(want)+")")
	agentSrv().RemoveUnits() // démarrage automatique par systemd des anciennes versions
	if code := agentSrv().RestartRunning(); code != 0 {
		ui.Note("L'agent tourne encore sur l'ancienne version : wsquashfs-launcher --agent stop, puis --agent")
	}
	ui.KV(0, ui.Pair{"Vérification", os.Args[0] + " --help"})
	return 0
}
