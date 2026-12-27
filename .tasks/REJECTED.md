# Rejected

## TASK-054: Moonshine pris pour gamescope : proton-cachyos remplacé par GE-Proton
**Priority:** P2
**Updated:** 2026-12-23 17:07

Dans une session Moonshine avec Steam Big Picture, `GAMESCOPE_WAYLAND_DISPLAY` est posée par Moonshine (`wayland-N`) et `gamescopeProton` (TASK-045) remplace proton-cachyos par GE-Proton. Constaté le 23/12/2026 dans SteamBox avec God of War Ragnarök ; l'image est normale sous proton-cachyos.

### Plan

- Rejetée le 23/12 : GE-Proton sous Moonshine convient (God of War y marche, manette comprise) ; correction annulée, jamais commitée.
- À savoir : un même jeu change de Proton selon le lancement (GE-Proton en Big Picture dans Moonshine, proton-cachyos sur le bureau), sur le même préfixe.
- Piste : GE-Proton par défaut partout, après essai de la vibration sur un jeu en mode XInput.

---
## TASK-040: Agent : mettre de côté les sauvegardes avant d'appliquer une poussée du manager
**Priority:** P0 | **Tags:** agent, sync, sauvegardes
**Updated:** 2026-12-20 22:09

Le 20/12/2026, une poussée du manager a remplacé le profil de Professor Layton sur SteamBox par celui du Deck, quasi vide. Les fichiers de la partie ont disparu sans aucune copie locale (`~/.local/share/wsquashfs/backups` n'a rien pour ce jeu).

**Cause (lecture du code) :** `savesPut` ([internal/agent/saves.go:224-233](internal/agent/saves.go#L224-L233)) n'archive la copie locale (`ArchiveLocal`) que si son empreinte diffère de l'état mémorisé. Il suppose que le manager a déjà cette version. Or le manager n'en garde que 3 (`KEEP_ARCHIVES`) : la version de SteamBox du 11/12 en était déjà sortie. Ensuite, `replaceFromArchive` ([internal/savesync/sync.go:667-671](internal/savesync/sync.go#L667-L671)) efface tout le périmètre de sauvegarde avant de poser l'archive reçue.

**Attendu :**
- avant de remplacer les sauvegardes d'un jeu par une poussée, l'agent archive **toujours** ce qu'il va écraser (sauf si c'est vide ou identique à ce qui arrive), dans `backups/<clé>-AAAAMMJJ-HHMMSS.tar.zst` comme `--erase` ;
- il garde les dernières archives (`backupsKept`, [backup.go:26](cmd/wsquashfs-launcher/backup.go#L26)), et la restauration se fait en une commande.

**Tests :**
- poussée sur un profil identique à l'état mémorisé → archive créée quand même, contenu restaurable ;
- poussée sur un jeu sans sauvegarde → pas d'archive vide.

Liée : manager TASK-038 (une sauvegarde sans partie ne doit jamais écraser les autres machines) et TASK-039 (historique).

### Plan

Close le 20/12 sans changement : ce n'est pas au client de gérer les sauvegardes, c'est le rôle du manager (décision de l'utilisateur). Le trou est la rotation du manager (3 versions), couvert par TASK-039 du manager.

---
## TASK-043: Bootstrapper EOS (WaitForExit=0) : jeu tué à la sortie du lanceur Epic sous Wine
**Priority:** P3 | **Tags:** bug, wine
**Updated:** 2026-12-20 22:03

**Constat (20/12/2026, Deck, wine-tkg 11.21) :** Professor Layton and the New World of Steam quitte en ~8 s, code 0, sans erreur. `LaytonGame.exe` est le bootstrapper EOS : `LaytonGame.ini` contient `ApplicationPath=L5LT_UE\Binaries\Win64\LaytonGame-Win64-Shipping.exe` et `WaitForExit=0`. Il place le jeu dans un job object puis quitte. Trace `+relay` : le jeu meurt 2 ms après `KERNEL32.ExitProcess` du bootstrapper. L'erreur `hid:udev_bus_init UDEV monitor creation failed` est sans rapport (présente aussi sur les jeux qui marchent).

Vérifié : avec `CMD=L5LT_UE/Binaries/Win64/LaytonGame-Win64-Shipping.exe` dans une surcharge `.autorun`, le jeu tourne (D3D12, steam_api64, EOSSDK chargés). Sous Proton (SteamBox), le bootstrapper fonctionne.

**À décider après la tâche umu-run :** si Proton suffit sur toutes les machines, rien à faire. Sinon, reconnaître ce bootstrapper (exe + `.ini` au même nom avec `ApplicationPath=` et `WaitForExit=0`) et lancer directement la cible.

L'utilisateur s'en occupe (20/12).

### Plan

Close le 20/12 sans changement : sous Proton (TASK-042), le bootstrapper EOS fonctionne sur le Deck avec la commande d'origine. Plus lieu d'être (décision de l'utilisateur).

---
