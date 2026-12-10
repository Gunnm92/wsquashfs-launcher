package agent

import (
	"os"
	"path/filepath"
	"strings"

	"wsquashfs-launcher/internal/ui"
)

// SetupRoms : --setup roms [DIR]... : remplace les dossiers roms déclarés, les seuls où l'agent
// installe des jeux ; sans dossier, les affiche. Tout est contrôlé avant d'écrire. L'agent relit
// agent.json à chaque demande : pas de redémarrage, les machines associées sont conservées.
func (s *Server) SetupRoms(dirs []string) int {
	if len(dirs) == 0 {
		roms := loadConfig().Roms
		if len(roms) == 0 {
			ui.StatusLine(ui.Skip, "Aucun dossier roms déclaré (wsquashfs-launcher --setup roms DOSSIER)")
			return 0
		}
		for _, dir := range roms {
			if isDirPath(dir) {
				ui.StatusLine(ui.OK, "Dossier roms : "+dir)
			} else {
				ui.StatusLine(ui.Fail, "Dossier roms absent : "+dir)
			}
		}
		return 0
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			ui.Error("dossier introuvable : " + dir)
			return 1
		}
		if !isDirPath(dir) {
			ui.Error("pas un dossier : " + dir)
			return 1
		}
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			if real, err = filepath.Abs(real); err == nil && real == "/" {
				ui.Error("la racine du système ne peut pas être un dossier roms")
				return 1
			}
		}
	}
	cfg, err := agentInit(dirs, 0)
	if err != nil {
		ui.Error("dossier roms non enregistré : " + err.Error())
		return 1
	}
	ui.StatusLine(ui.OK, "Dossiers roms : "+strings.Join(cfg.Roms, ", "))
	return 0
}
