package savesync

// Premier lancement d'un jeu sur cette machine (son prefix vient d'être créé) : la partie part de la
// sauvegarde du manager, s'il en a une. Fait par le lanceur : l'agent peut être arrêté, et le jeu peut
// avoir été copié à la main.

import (
	"os"
	"path/filepath"
	"time"

	"wsquashfs-launcher/internal/ui"
)

// Attentes au lancement, plus courtes que celles de --sync : le joueur attend son jeu.
const (
	firstListWait  = 10 * time.Second
	firstFetchWait = 30 * time.Second
	firstStallWait = 10 * time.Second
)

// ReceiveFirst : le prefix du jeu name vient d'être créé (users : son drive_c/users), ou va l'être par
// Proton (profile : le profil qu'il créera, "" si users existe déjà) ; demande au
// manager s'il a une partie de ce jeu et la récupère. L'appelant tient le verrou du jeu et garantit
// qu'aucune sauvegarde n'existait ici. Seulement avec la synchro automatique. Un manager absent ou en
// erreur n'empêche jamais le lancement. Vrai si une partie a été récupérée.
func (s *Syncer) ReceiveFirst(name, users, profile string) bool {
	cfg := LoadConfig()
	peer, ok := ManagerPeer(cfg)
	if !ok || !cfg.Auto || !ValidGame(name) {
		return false
	}
	env := s.env
	env.HeaderTimeout, env.FetchHeaderTimeout, env.StallTimeout = firstListWait, firstFetchWait, firstStallWait
	client := New(env).NewClientDial(peer, cfg.ID, s.autoDialTimeout())
	ui.Note("Premier lancement ici : recherche d'une sauvegarde sur le manager")
	remote, err := client.List()
	if err != nil {
		firstFailed(err)
		return false
	}
	found := false
	for _, r := range remote {
		if r.Name == name && r.Fingerprint != "" && (r.GameSize == nil || *r.GameSize > 0) {
			found = true
		}
	}
	if !found {
		ui.Note("Aucune sauvegarde de ce jeu sur le manager : nouvelle partie")
		return false
	}
	if profile != "" {
		if err := os.MkdirAll(filepath.Join(users, profile), 0o755); err != nil {
			firstFailed(err)
			return false
		}
	}
	t := s.GameTarget(name, users)
	fp, err := client.Fetch(t)
	if err != nil {
		if profile != "" { // vides : le prochain lancement est encore le premier
			_ = os.Remove(filepath.Join(users, profile))
			_ = os.Remove(users)
		}
		firstFailed(err)
		return false
	}
	ui.StatusLine(ui.OK, "Sauvegarde récupérée du manager : la partie reprend ici")
	// Base commune : la sortie du jeu n'enverra que ce qui aura changé. Un échec ici ne coûte qu'une
	// comparaison de plus à la prochaine synchro.
	if err := SaveState(s.StateRoot(), PeerID(peer), name, t.Fingerprint(t.Files())); err != nil {
		ui.Warn("état de synchro non enregistré : " + err.Error())
	}
	if err := client.Ack(name, fp); err != nil {
		ui.Warn("état de synchro non confirmé au manager : " + err.Error())
	}
	return true
}

func firstFailed(err error) {
	if IsUnreachable(err) {
		ui.Note("Manager injoignable : nouvelle partie, à départager plus tard si une sauvegarde existe ailleurs")
		return
	}
	ui.Warn("sauvegarde du manager non récupérée : " + err.Error())
}
