# Done

## TASK-001: Fin de partie : arrêt automatique des processus Wine restants après la sortie du jeu
**Priority:** P1 | **Tags:** wine, fin-de-partie
**Updated:** 2026-12-06 12:47

Option A (décidée le 06/12/2026) : arrêt automatique des restes Wine une fois le jeu terminé, avec l'entrée tray « Quitter le jeu en cours » en secours.

**Constat sur Tempest Rising (06/12, 13:18)** : le joueur quitte par le menu et la fenêtre se ferme. `Tempest-Win64-Shipping.exe` continue de tourner (environ 180 % de CPU) pendant 1 à 2 min, puis se termine. Ensuite **`umu.exe` ne se termine jamais** : il dort, sans processus fils, avec les services Wine du préfixe (services.exe, explorer.exe, winedevice…). Toute la chaîne (`proton waitforexitandrun` → `umu-run` → wsquashfs-launcher, puis `wineserver -w` dans `runGame`) attend donc sans limite. Le fantôme du 05-06/12 avait la même pile, mais avec le .exe du jeu lui-même encore vivant après 9 h, à 0 % de CPU.

**Conséquence pour l'implémentation** : surveiller `umu-run` ne suffit pas. Le lanceur doit suivre le processus de l'exécutable du jeu (PID retrouvé par son chemin dans le préfixe, y compris s'il renomme ses threads). Quand celui-ci a disparu et que, après un délai court, il ne reste dans le préfixe que umu.exe et les services Wine (ou des processus inactifs), il faut faire `wineserver -k`, journaliser les processus arrêtés, puis faire le démontage normal. Rien ne doit changer tant que l'exécutable du jeu tourne.

**Hors périmètre ici (suite possible)** : jeu dont l'exécutable ne se termine jamais après la fermeture de sa fenêtre (option B, détection des fenêtres KWin/gamescope) ; fichier d'état steambox-game écrit par le lanceur (Hotkey+Start / Alt+F4 hors ES) ; ménage des sessions orphelines.

### Plan

Fait (06/12/2026) :
- `endwatch.go` : pendant la partie, relevé des processus Windows du préfixe toutes les 2 s ; les programmes de `C:\windows\` et de Proton comptent comme Wine, tout autre .exe comme le jeu. Une fois le jeu vu puis disparu depuis `EXIT_GRACE` (30 s par défaut, `0` = jamais) : SIGTERM/SIGKILL des restes du préfixe et du wineserver, puis de la chaîne umu/Proton (umu-run, bwrap, pv-adverb) si elle ne rend pas la main en 10 s. La partie finit ensuite normalement (démontage, synchro des sauvegardes).
- `--stop [jeu]` : SIGUSR1 au lanceur (PID dans `sessions/<jeu>.pid`), qui fait le même arrêt tout de suite. Tray : « Quitter : <jeu> », visible seulement pendant une partie.
- Réglage `EXIT_GRACE` / `WSQUASHFS_EXIT_GRACE`, aide, complétion, `--show`, README, QUICKSTART, `tests/expected.out` ; tests Go (classement des processus, descendants, fichier PID, `--stop`).
- Validé sur Tempest Rising dans SteamBox : fin normale inchangée ; « Quitter » du tray → tout arrêté et démonté en 2 s ; **arrêt automatique réel** : le jeu se termine à 13:46:54, umu.exe reste en affichant une fenêtre de rapport de bug (cause des fantômes), arrêté avec les services et le wineserver à 13:47:27, pv-adverb arrêté 10 s plus tard, lanceur terminé et image démontée à 13:47:39.
- Non vérifié ici : `tests/run-tests.sh` (FUSE absent dans code-server). Reste hors périmètre : l'option B (.exe du jeu qui ne se termine jamais, sans fenêtre).

---
