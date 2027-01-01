package savesync

// Mesure de la partie : taille, date et contenu des sauvegardes sans les fichiers hors partie
// (journaux, rapports de plantage, caches de pipeline et de shaders), réécrits à chaque démarrage
// d'un jeu. Comptés, ils font paraître « plus récente » la copie d'une machine qui n'a jamais joué
// (cas Professor Layton du 20/12/2026 : le journal EOS d'un premier lancement sur le Deck a battu
// la partie de SteamBox). Règle commune avec le manager : contract/cases/save-noise.yaml.

import (
	"regexp"
	"strings"
)

// noiseDirs : dossiers dont tout le contenu est hors partie (casse ignorée).
var noiseDirs = map[string]bool{
	"logs": true, "crashes": true, "crashreportclient": true, "crashdumps": true, "temp": true,
	"d3dscache": true, "dxcache": true, "inetcache": true, "nvidia": true,
}

// noiseSuffixes : fins de nom de fichier hors partie.
var noiseSuffixes = []string{".log", ".dmp", ".mdmp", ".upipelinecache", ".ushaderprecache"}

// rotatedLog : journaux tournés (game.log.1, game.log.old, game.log.bak).
var rotatedLog = regexp.MustCompile(`\.log\.(\d+|old|bak)$`)

// IsNoiseFile : vrai si le fichier rel (chemin relatif, « / ») est hors partie (save-noise.yaml).
func IsNoiseFile(rel string) bool {
	var parts []string
	for _, p := range strings.Split(strings.ToLower(strings.ReplaceAll(rel, "\\", "/")), "/") {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return false
	}
	name := parts[len(parts)-1]
	for _, d := range parts[:len(parts)-1] {
		if noiseDirs[d] || strings.Contains(d, "shadercache") {
			return true
		}
	}
	for _, s := range noiseSuffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return name == "output_log.txt" || rotatedLog.MatchString(name)
}

// GameMeasure : la partie d'une copie. Size : octets des fichiers de partie (0 : aucune partie) ;
// Newest : date du plus récent (s) ; Content : empreinte de leurs contenus ("" sans partie, ou si un
// fichier est illisible).
type GameMeasure struct {
	Size    int64
	Newest  int64
	Content string
}

// Game : mesure de la partie des fichiers de la cible. Le profil unique est remplacé par
// syncProfileToken comme dans l'archive (décidé sur tous les fichiers) : même valeur que celle que le
// manager calcule sur l'archive reçue.
func (t Target) Game(files []File) GameMeasure {
	var game []File
	for _, f := range files {
		if !IsNoiseFile(f.Rel) {
			game = append(game, f)
		}
	}
	single := !t.Plain && len(fileProfiles(files)) == 1
	return GameMeasure{Size: SaveSize(game), Newest: NewestSave(game), Content: contentFingerprintOf(t.Dir, game, single)}
}

// sizeTolerance : tailles de partie à moins de 10 % de la plus lourde, comptées comme égales.
const sizeTolerance = 0.10

// ahead : règle de la taille, comme ahead du manager : > 0 si la copie a est la plus avancée, < 0 si
// c'est b, 0 si on ne peut pas trancher. Une copie avec partie gagne sur une copie sans partie ; sinon
// la plus lourde quand l'autre fait moins de 90 % de son poids ; à 10 % près, la plus récente.
func ahead(aSize, aNewest, bSize, bNewest int64) int {
	if (aSize > 0) != (bSize > 0) {
		if aSize > 0 {
			return 1
		}
		return -1
	}
	big, small := max(aSize, bSize), min(aSize, bSize)
	if float64(small) < float64(big)*(1-sizeTolerance) {
		if aSize > bSize {
			return 1
		}
		return -1
	}
	switch {
	case aNewest > bNewest:
		return 1
	case aNewest < bNewest:
		return -1
	}
	return 0
}

// lightFloor : base connue, part du poids de l'autre copie sous laquelle le seul côté changé ne gagne plus.
const lightFloor = 0.50

// tooLight : la partie du seul côté changé a perdu plus de la moitié du poids de l'autre (ou n'a plus de
// partie), comme too_light du manager. Seuil plus bas que sizeTolerance : un jeu qui fait tourner ses
// sauvegardes automatiques maigrit sans rien perdre (Age of Mythology, 25 Mo puis 20 Mo).
func tooLight(changed, other int64) bool {
	return float64(changed) < float64(other)*lightFloor
}
