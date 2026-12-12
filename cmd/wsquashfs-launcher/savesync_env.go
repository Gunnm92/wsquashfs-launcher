package main

// Environnement de la synchro des sauvegardes (internal/savesync) : ce que le paquet reçoit du lanceur.

import (
	"wsquashfs-launcher/internal/savesync"
)

// syncMaxBody : taille maximale d'une archive reçue (--sync, agent et synchro). Variable pour les tests.
var syncMaxBody int64 = savesync.DefaultMaxBody

// syncer : la synchro des sauvegardes, avec les dossiers et les fonctions du lanceur du moment.
func syncer() *savesync.Syncer {
	return savesync.New(syncEnv())
}

// autoSyncAfterGame : à la sortie d'un jeu, envoi de sa partie au manager (--sync auto). Un jeu
// qui déclare SAVEDIR/SAVEFILES (lus au lancement) garde ses sauvegardes hors du prefix : rien.
func autoSyncAfterGame(name string) {
	syncer().AutoAfterGame(name, launch.savedirKey != "" || launch.savefilesKey != "")
}

// syncEnv : ce que savesync reçoit du lanceur.
func syncEnv() savesync.Env {
	return savesync.Env{
		CacheDir:        conf.cacheDir,
		SavesDir:        conf.savesDir,
		LockIdleGame:    lockIdleGame,
		GameUsesSaveDir: gameUsesSaveDir,
		ArchiveUsers:    archiveUsers,
		CopyUsersStash:  copyUsersStash,
		DropBackups:     dropBackups,
		BackupDir:       backupDir,
		AgentRunning: func() bool {
			_, running := agentSrv().Running()
			return running
		},
		CertFingerprint: agentSrv().CertFingerprint,
		AgentRoms:       func() []string { return agentSrv().LoadConfig().Roms },
		ImageSystem:     romsImageSystem,
		MaxBody:         syncMaxBody,
	}
}

// romsImageSystem : système de l'image au nom exact name dans les dossiers roms/ (savesync.Env.ImageSystem) :
// un ancien dossier jamais lancé ici n'est pas pris par l'autre version du jeu (PC ou arcade).
func romsImageSystem(name string) (string, bool) {
	p := romsIndex("").exact[name]
	if p == "" {
		return "", false
	}
	return gameSystem(p), true
}
