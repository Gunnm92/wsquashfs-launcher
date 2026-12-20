# Backlog

## TASK-043: Bootstrapper EOS (WaitForExit=0) : jeu tué à la sortie du lanceur Epic sous Wine
**Priority:** P3 | **Tags:** bug, wine
**Updated:** 2026-12-20 22:01

**Constat (20/12/2026, Deck, wine-tkg 11.21) :** Professor Layton and the New World of Steam quitte en ~8 s, code 0, sans erreur. `LaytonGame.exe` est le bootstrapper EOS : `LaytonGame.ini` contient `ApplicationPath=L5LT_UE\Binaries\Win64\LaytonGame-Win64-Shipping.exe` et `WaitForExit=0`. Il place le jeu dans un job object puis quitte. Trace `+relay` : le jeu meurt 2 ms après `KERNEL32.ExitProcess` du bootstrapper. L'erreur `hid:udev_bus_init UDEV monitor creation failed` est sans rapport (présente aussi sur les jeux qui marchent).

Vérifié : avec `CMD=L5LT_UE/Binaries/Win64/LaytonGame-Win64-Shipping.exe` dans une surcharge `.autorun`, le jeu tourne (D3D12, steam_api64, EOSSDK chargés). Sous Proton (SteamBox), le bootstrapper fonctionne.

**À décider après la tâche umu-run :** si Proton suffit sur toutes les machines, rien à faire. Sinon, reconnaître ce bootstrapper (exe + `.ini` au même nom avec `ApplicationPath=` et `WaitForExit=0`) et lancer directement la cible.

L'utilisateur s'en occupe (20/12).

### Plan

20/12 : sous Proton (TASK-042), le bootstrapper fonctionne sur le Deck avec la commande d'origine (jeu en marche à 170 s). Le défaut ne reste que pour une machine sans umu ni Proton (Wine seul). À décider : détecter le bootstrapper, ou ne rien faire.

---
## TASK-041: Premier lancement sur une machine : partir de la sauvegarde du manager
**Priority:** P1 | **Tags:** sync, sauvegardes
**Updated:** 2026-12-20 21:55

But : reprendre une partie sur n'importe quelle plateforme. Aujourd'hui, un jeu installé sur une nouvelle machine démarre sans sauvegarde : le joueur repart de zéro, et sa sauvegarde vide entre en concurrence avec les autres (cas Professor Layton, 20/12/2026).

**À décider avec l'utilisateur** (la décision du 15-16/11 était « pas de récupération au lancement ») :
- soit le manager envoie la sauvegarde à l'installation du jeu par l'agent ;
- soit le lanceur, au **premier** lancement seulement (aucune sauvegarde locale pour ce jeu), demande la version du manager, sans bloquer si le manager est injoignable ;
- dans tous les cas, jamais par-dessus une sauvegarde locale existante.

Tests : jeu jamais lancé + version au manager → sauvegarde présente avant le démarrage ; manager injoignable → lancement normal, rien d'envoyé ensuite comme référence (voir la tâche du manager).

---
## TASK-040: Agent : mettre de côté les sauvegardes avant d'appliquer une poussée du manager
**Priority:** P0 | **Tags:** agent, sync, sauvegardes
**Updated:** 2026-12-20 21:56

Le 20/12/2026, une poussée du manager a remplacé le profil de Professor Layton sur SteamBox par celui du Deck, quasi vide. Les fichiers de la partie ont disparu sans aucune copie locale (`~/.local/share/wsquashfs/backups` n'a rien pour ce jeu).

**Cause (lecture du code) :** `savesPut` ([internal/agent/saves.go:224-233](internal/agent/saves.go#L224-L233)) n'archive la copie locale (`ArchiveLocal`) que si son empreinte diffère de l'état mémorisé. Il suppose que le manager a déjà cette version. Or le manager n'en garde que 3 (`KEEP_ARCHIVES`) : la version de SteamBox du 11/12 en était déjà sortie. Ensuite, `replaceFromArchive` ([internal/savesync/sync.go:667-671](internal/savesync/sync.go#L667-L671)) efface tout le périmètre de sauvegarde avant de poser l'archive reçue.

**Attendu :**
- avant de remplacer les sauvegardes d'un jeu par une poussée, l'agent archive **toujours** ce qu'il va écraser (sauf si c'est vide ou identique à ce qui arrive), dans `backups/<clé>-AAAAMMJJ-HHMMSS.tar.zst` comme `--erase` ;
- il garde les dernières archives (`backupsKept`, [backup.go:26](cmd/wsquashfs-launcher/backup.go#L26)), et la restauration se fait en une commande.

**Tests :**
- poussée sur un profil identique à l'état mémorisé → archive créée quand même, contenu restaurable ;
- poussée sur un jeu sans sauvegarde → pas d'archive vide.

Liée : manager TASK-038 (une sauvegarde sans partie ne doit jamais écraser les autres machines) et TASK-039 (historique).

---
