package main

// Environnement de la synchro des sauvegardes (internal/savesync) : ce que le paquet reçoit du lanceur.

import (
	"path/filepath"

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

// receiveFirstSave : prefix tout juste créé, avant le jeu : sauvegarde du manager récupérée s'il en a
// une. Avec umu, Proton ne crée le prefix qu'en lançant le jeu : la sauvegarde est posée avant, dans son
// profil steamuser, et il complète autour sans toucher aux fichiers présents.
// Rien pour un jeu qui garde ses sauvegardes hors du prefix (SAVEDIR/SAVEFILES), ni pour un dossier installé qui porte son propre prefix (jamais synchronisé, voir UsersDir).
func receiveFirstSave() {
	if !launch.newPrefix || launch.savedirKey != "" || launch.savefilesKey != "" ||
		(launch.dirMode && launch.packagedPrefix) {
		return
	}
	users := filepath.Join(launch.winePoint, "drive_c", "users")
	profile := ""
	if launch.umuRun != "" && !isDirPath(users) {
		profile = "steamuser"
	}
	if syncer().ReceiveFirst(launch.saveKey, users, profile) {
		chownToTarget(filepath.Dir(users)) // drive_c, créé ici avant Proton
	}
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
		Exe:             launcherExe,
		CertFingerprint: agentSrv().CertFingerprint,
		AgentRoms:       func() []string { return agentSrv().LoadConfig().Roms },
		MaxBody:         syncMaxBody,
	}
}
