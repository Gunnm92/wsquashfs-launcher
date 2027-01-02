# Done

## TASK-054: Moonshine pris pour gamescope : proton-cachyos remplacé par GE-Proton
**Priority:** P2
**Updated:** 2027-01-02 10:20

Dans une session Moonshine avec Steam Big Picture, `GAMESCOPE_WAYLAND_DISPLAY` est posée par Moonshine (`wayland-N`) et `gamescopeProton` (TASK-045) remplace proton-cachyos par GE-Proton. Constaté le 23/12/2026 dans SteamBox avec God of War Ragnarök ; l'image est normale sous proton-cachyos.

### Plan

- Rejetée le 23/12, rouverte le 02/01/2027 : `PROTON_DEFAULT=proton-cachyos` (TASK-057) était ignoré dans Moonshine.
- `underGamescope` (runners.go) : vrai seulement si `GAMESCOPE_WAYLAND_DISPLAY` commence par `gamescope-` ; Moonshine y met `wayland-N`. Steam Deck inchangé. Test `TestProtonDefaultMoonshine`, README.
- Effet vérifié dans SteamBox : proton-cachyos est bien pris dans Moonshine.
- Star Wars Galactic Racer y donne un écran noir (Xid 13) : surcharge du jeu `PROTON=GE-Proton` + `ENV=PROTON_SONY_AUTO_XINPUT=0`, sans cette variable la DualSense est ignorée. Rien à changer dans le lanceur.

---
## TASK-061: Fin de partie signalée au manager aussi quand le lanceur est arrêté ou tué
**Priority:** P1 | **Tags:** sync, agent
**Updated:** 2027-01-01 19:04

Un jeu coupé par un signal (session de streaming fermée) n'envoyait jamais `exit` : le manager le gardait « en jeu » et ne remontait pas sa sauvegarde (TASK-050 du manager).

### Plan

- Signal : `exit` envoyé après l'arrêt de Wine, sans `code`, une seule fois (reportGameEnd).
- Lanceur tué : l'agent le voit par inotify sur le verrou du jeu et envoie `exit` à sa place (session_watch.go) ; aucune minuterie.
- Sessions orphelines retirées au démarrage de l'agent.
- Vérifié : tests Go (-race), lint ; scénarios FUSE par la CI.

---
## TASK-060: Cache de shaders NVIDIA : un dossier par jeu, limite relevée à 50 Gio
**Priority:** P2
**Updated:** 2026-12-28 23:45

Constaté par l'utilisateur le 29/12/2026 dans SteamBox : cache de 28 Go, `--clean` ne retire rien et ne dit rien.

Cause : la limite (TASK-022) retire des dossiers `GLCache/<application>` entiers, du plus ancien au plus récent. Le pilote range presque tous les jeux dans le même dossier (27,7 Go) : toujours récent, il n'est jamais retiré.

Décisions de l'utilisateur : ancien dossier commun supprimé à la main, pas de code de reprise ; 20 Gio trop juste, ne pas recalculer les shaders pour rien.

### Plan

**Fait (29/12/2026)**
- Un dossier de shaders par jeu : `shaders/nvidia/<clé>` (`nvidiaGameCache`). La purge retire des jeux entiers, du plus anciennement joué au plus récent.
- Limite de 50 Gio, jamais un jeu des 30 derniers jours (20 Gio et 14 jours avant).
- `--clean` donne la taille du cache dans son bilan. `--clean <jeu>` retire les shaders du jeu si son image a disparu, pas si le disque n'est sans doute pas monté.
- Ancien dossier commun (27,7 Go) supprimé à la main dans SteamBox. Pas de code de reprise : sur aibox, un ancien `GLCache` compte comme un jeu et vieillit.

---
## TASK-059: Fenêtre Settings : boutons « Annuler » et « Appliquer » rognés en bas
**Priority:** P2
**Updated:** 2026-12-28 23:09

Constaté par l'utilisateur le 29/12/2026 : dans la fenêtre Settings (TASK-058), les boutons du bas sont coupés.

Cause probable (`tray_settings.qml`) : la barre du bas est dimensionnée sur ses boutons, puis la rangée ajoute 6 px de marges (`anchors.margins`) qui ne comptent pas dans cette hauteur.

### Plan

**Fait (29/12/2026)**
- Cause : les marges de 6 px étaient posées dans la rangée, donc non comptées dans la hauteur de la barre (boutons de 11 à 45 px dans 43 px sur SteamBox).
- `tray_settings.qml` : marges portées par la barre, côté par côté (les styles ignorent `padding` seul).
- La fenêtre s'élargit si les boutons ne tiennent pas dans 520 px (police agrandie).
- `TestSettingsButtonsNotClipped` : mesure la vraie fenêtre hors écran (style de Plasma, police 10 et 14, Fusion, Basic) ; sauté sans `qml6`, donc à lancer dans SteamBox.

---
## TASK-053: Synchro : « Réseau local uniquement » affiché même quand elle passe par Internet
**Priority:** P3 | **Tags:** sync, texte
**Updated:** 2026-12-28 23:05

Constat du 22/12/2026 dans le journal de l'agent du Steam Deck : la synchro au réveil, faite avec le manager par son adresse publique, se termine par « Réseau local uniquement. Versions écartées en cas de conflit : … ». La phrase est fausse depuis l'adresse publique du manager (TASK-049).

À faire :
- `internal/savesync/sync_cmd.go`, fin de `syncRun` : retirer « Réseau local uniquement », garder le dossier des versions écartées ;
- même fonction : revoir le sous-titre « réseau local » et le message « injoignable (éteinte ou hors du réseau local) » quand la machine est le manager ;
- mettre à jour `tests/expected.out` (scénarios sync-*).

Texte seulement, aucun changement de comportement. À joindre à la prochaine modification du lanceur, sans publier une version juste pour ça.

### Plan

**Fait (29/12/2026)**
- `syncRun` : la note de fin ne dit plus que « Versions écartées en cas de conflit : … ».
- Sous-titre selon les machines (`syncVia`) : « avec le manager », « réseau local » ou « manager et réseau local ».
- Manager éteint : « manager injoignable (éteint, ou pas de réseau) ».
- Test `TestSyncRunSaysHowItSynced` ; `expected.out` : 7 lignes changées. Aucun changement de comportement.

---
## TASK-056: --clean <jeu> : ne nettoyer que ce jeu, ne rien faire s'il n'est pas reconnu
**Priority:** P1
**Updated:** 2026-12-28 23:04

**Constaté le 2026-12-27 dans SteamBox** : `ws --clean "Games/God of War Ragnarok.pc/"` a nettoyé toute la ludothèque (214 doublons retirés dans 12 autres jeux, 658 Mo), sauf le jeu demandé, ignoré car en cours ou monté. Aucun message n'a dit que l'argument n'était pas pris en compte.

**Cause** : `maintenanceMain` (maintenance.go) appelle `cmdClean()` sans lui passer `launch.cmdArgs`. L'argument est ignoré, qu'il désigne un jeu connu ou non.

**Attendu**
- `--clean <jeu>` : ne traite que ce jeu (sa copie de travail et ses doublons). Rien de global : ni archives, ni jeux orphelins, ni anciens Proton, ni cache de shaders NVIDIA.
- Jeu désigné par son nom, sa clé, son image `.wsquashfs` ou son dossier `.pc`, avec ou sans `/` final, comme `--clear` et `--erase`.
- Jeu non reconnu : message clair, rien n'est supprimé, code de sortie différent de 0.
- Jeu en cours ou monté : message clair, rien n'est supprimé, aucun autre jeu touché.
- Plusieurs arguments ou option inconnue : erreur d'usage, rien n'est supprimé.
- `--clean` sans argument : ménage global, inchangé.

**À traiter avec : argument vide de `--clear` et `--erase`** (lu dans le code, pas exécuté)
- `GameNameOf("")` rend `.`, `savedKey` le laisse tel quel, et `saveTargetsOf` accepte car `savesDir/.` existe. La cible devient le dossier de **toutes** les sauvegardes : `keepOnlyUsers` (--clear) ou `forgetGameSaves` (--erase) le viderait. Cas possible : `ws --erase "$JEU"` avec une variable vide. Dans un terminal, la confirmation annonce « 1 jeu ».
- Refuser dans `saveTargetsOf` tout nom vide ou refusé par `ValidGame`.
- Jeu inconnu : ces deux commandes ne suppriment rien, mais sortent avec le code 0. Rendre un code d'erreur, et adapter le scénario `clear-none` de `tests/run-tests.sh`.

**Tests** : jeu connu, inconnu, en cours, chemin `.pc/`, argument vide (`""`, `/`, `.`), sans argument ; vérifier que les autres jeux, les archives et les Proton ne bougent pas. Mettre à jour README, QUICKSTART, aide et complétion (`--clean` propose les jeux).

### Plan

**Fait (29/12/2026)**
- `--clean <jeu>` : copies de travail et doublons de ce jeu seul (`cleanGame`), rien de global. Jeu en cours ou monté : refus, rien de touché. Sans argument : inchangé.
- `gameArg`, commun à --clean, --clear et --erase : nom, clé, image ou dossier `.pc`. Un chemin désigne son propre contexte, pas un homonyme d'un autre système. Refus d'un nom vide, `/`, `.`, `..`, d'une option ou de plusieurs jeux.
- Jeu inconnu : code 1 pour les trois commandes.
- Tests `clean_game_test.go`, 9 scénarios ajoutés, `clear-none` et `erase-none` adaptés. Aide, README, QUICKSTART, complétion, aide du manager.
- Non changé : --clear et --erase d'un seul jeu suppriment toujours les copies de travail de tous les jeux arrêtés (sans perte).

---
## TASK-058: Icône : fenêtre Settings (Proton par défaut, composants, dossiers roms)
**Priority:** P2 | **Tags:** tray, setup
**Updated:** 2026-12-28 22:39

Entrée « Settings… » dans l'icône, qui ouvre une vraie fenêtre Qt (`qml6`, installé avec Plasma) : Proton par défaut, installation des composants, dossiers roms, icône à l'ouverture de session, installation complète dans un terminal. `--setup` reste tel quel, documentation comprise.

### Plan

**Fait (28/12)**
- « Settings… » dans l'icône : fenêtre `tray_settings.qml` affichée par `qml6`, logique dans `tray_settings.go`. État lu à l'ouverture, seul ce qui a changé est appliqué.
- Composants installés par `--setup <composant>`, dossiers par `--setup roms`, installation complète dans un terminal. `--setup` inchangé.
- Famille de Proton absente : installée d'abord ; en cas d'échec l'ancien choix reste.
- Vérifié dans SteamBox : rendu avec le thème Plasma, et bout en bout sur un bus privé (vrai menu, vrai qml6, GXVK installé, HOME jetable).
- Reste : essai à la souris sur aibox et sur le Deck en mode Bureau (`qml6` vu dans les paquets de SteamOS 3.7 à 3.9, pas sur le Deck, éteint).

---
## TASK-057: Proton par défaut réglable : clé PROTON_DEFAULT (lanceur et manager)
**Priority:** P2 | **Tags:** proton, manager
**Updated:** 2026-12-28 22:39

Choisir la famille de Proton par défaut de la machine (GE-Proton, proton-cachyos, UMU-Proton), toujours dans sa version la plus récente installée. Aujourd'hui GE-Proton est codé en dur (TASK-055).

`PROTON=` dans les réglages machine ne convient pas : il passe devant le `WINE=` d'un jeu, fait ignorer le runner joint à l'image et bloque le lancement si ce Proton manque.

### Plan

**Fait (28/12)**
- `PROTON_DEFAULT` lue par les couches de réglages ; la famille choisie passe en tête de `findProtonRunner`. Sans la clé, ordre inchangé (GE-Proton).
- Famille absente ou valeur inconnue : avertissement, le jeu part avec l'ordre habituel. Visible dans `--show` et `--doctor`.
- `SetMachineDefault` (agent) ne change que la ligne de la clé. Protocole inchangé.
- Manager : clé dans le formulaire des machines et l'aide ; ordre automatique des Proton de l'aide remis à jour (il datait d'avant TASK-055).
- `PROTON=`, `WINE=`, `--wine`, runner joint et version exacte du préfixe l'emportent ; Proton-CachyOS remplacé sous gamescope.
- Vérifié : tests Go, 177 + 10 scénarios (3 nouveaux) dans SteamBox, suite du manager.

---
## TASK-055: GE-Proton par défaut partout : plus de changement de Proton entre bureau et Steam
**Priority:** P1 | **Tags:** proton, shaders
**Updated:** 2026-12-27 09:11

Demande du 27/12/2026 : sur SteamBox, un même jeu tourne sous proton-cachyos depuis le bureau et sous GE-Proton depuis Steam (gamescope). Chaque passage de l'un à l'autre relance le calcul des shaders. GE-Proton doit passer en priorité partout.

Cause :
- `findProtonRunner` prend proton-cachyos d'abord, `gamescopeProton` le remplace par GE-Proton sous gamescope (TASK-045) ;
- `config_info` ne départage pas : GE-Proton 11-19 et proton-cachyos 20261204 écrivent tous deux `11.0-100` ;
- les prefixes marqués `CachyOS-11.0-100` (6 sur SteamBox) resteraient sur proton-cachyos même avec un ordre inversé.

### Plan

Fait le 27/12 :
- `findProtonRunner` : version exacte du prefix, sinon GE-Proton le plus récent, famille du prefix, proton-cachyos, UMU-Proton. `gamescopeProton` ne sert plus que sans GE-Proton.
- `--setup` installe GE-Proton par défaut (repli proton-cachyos, puis UMU-Proton) ; aide, README et docs à jour.
- Vérifié : tests Go (-race), 174 + 10 scénarios dans SteamBox, et choix réel avec les Proton installés (faux umu) : GE-Proton11-19 au bureau et sous gamescope, pour un prefix neuf, `11.0-100` et `CachyOS-11.0-100`.
- Contrepartie : pas de vibration DualSense en mode XInput sous GE-Proton ; `PROTON=proton-cachyos` par jeu.
- Reste : pousser sur main (publie la release), puis mettre le lanceur à jour sur SteamBox.

---
## TASK-052: Synchro au réveil faite par l'agent : ni mot de passe, ni commande
**Priority:** P1 | **Tags:** sync, tray
**Updated:** 2026-12-22 02:55

Demande du 22/12/2026 : taper une commande et un mot de passe n'est pas pratique sur le Steam Deck. L'événement de réveil est public (logind, bus système) : un service utilisateur peut l'attendre.

### Plan

- Fait : l'agent en marche (lancé par systemd en Big Picture) attend le signal PrepareForSleep de logind et lance `--sync wake` (interne) à chaque réveil, si la synchro auto est active. L'unité système, sudo et `--sync wake on|off` disparaissent.
- Bus perdu : rejoint après 1 min ; pas de logind (conteneur) : une ligne au journal, rien de plus.
- Vérifié : tests avec un vrai dbus-daemon, scénarios SteamBox, coût au repos mesuré sur aibox.
- Reste : une vraie sortie de veille sur le Deck.

---
## TASK-041: Premier lancement sur une machine : partir de la sauvegarde du manager
**Priority:** P1 | **Tags:** sync, sauvegardes
**Updated:** 2026-12-22 02:34

But : reprendre une partie sur n'importe quelle plateforme. Aujourd'hui, un jeu installé sur une nouvelle machine démarre sans sauvegarde : le joueur repart de zéro, et sa sauvegarde vide entre en concurrence avec les autres (cas Professor Layton, 20/12/2026).

**Point du 21/12 :** l'utilisateur installe aussi par **copie directe**, sans passer par le manager : un envoi à l'installation ne couvrirait pas ce cas, seule la récupération au premier lancement par le lanceur le couvrirait. Depuis TASK-044 (agent 21) et TASK-038 du manager, une copie sans partie ne gagne plus jamais : la machine reçoit la version du manager à la synchro suivante, mais seulement après ce premier lancement.

**À décider avec l'utilisateur** (la décision du 15-16/11 était « pas de récupération au lancement ») :
- soit le manager envoie la sauvegarde à l'installation du jeu par l'agent ;
- soit le lanceur, au **premier** lancement seulement (aucune sauvegarde locale pour ce jeu), demande la version du manager, sans bloquer si le manager est injoignable ;
- dans tous les cas, jamais par-dessus une sauvegarde locale existante.

Tests : jeu jamais lancé + version au manager → sauvegarde présente avant le démarrage ; manager injoignable → lancement normal, rien d'envoyé ensuite comme référence (voir la tâche du manager).

### Plan

- Décision (22/12) : au premier lancement (création du préfixe), la machine demande au manager s'il a une sauvegarde et la récupère après cette création.
- Fait : internal/savesync/first_launch.go, appelé après preparePrefix ; délais bornés, le jeu part toujours ; jamais par-dessus une sauvegarde locale, ni avec SAVEDIR/SAVEFILES, ni sans synchro automatique.
- Proton : posée juste avant, dans users/steamuser (un vrai GE-Proton la conserve).
- Vérifié : tests Go et scénarios réels first-launch-wine, -again, -umu, kernel-first-launch.

---
## TASK-051: Synchro au réveil de la machine (Steam Deck), sans processus résident
**Priority:** P1 | **Tags:** sync, agent
**Updated:** 2026-12-22 02:34

Demande du 22/12/2026 : à la sortie de veille, le client dit au manager qu'il est de retour. Rien ne reste en marche.

### Plan

- Fait : `--sync wake on|off|run` (internal/savesync/wake.go), unité système oneshot ; rien ne reste en marche. Au réveil : attente du manager 1 min au plus, adresses relues, synchro avec lui seul, parties jamais envoyées comprises.
- Fait : l'agent annonce `online` au démarrage ; contrat et agent en version 23 ; internal/systemd partagé avec l'unité de l'agent.
- Vérifié : tests Go, unité acceptée par systemd-analyze sur aibox.
- Reste : essai réel sur le Deck (veille, et tenue de l'unité après une mise à jour de SteamOS).

---
## TASK-050: L'agent mis à jour à distance ne redémarre pas
**Priority:** P1 | **Tags:** agent
**Updated:** 2026-12-22 01:56

Constaté sur aibox le 22/12/2026 (et dans le journal de SteamBox) : après POST /v1/update, l'agent écrit « agent déjà en marche » puis s'arrête. Depuis le 12/12 (248b16b).

### Plan

- Fait : relancé sur place (exec), l'agent garde le PID inscrit dans agent.pid ; `serve` ignore son propre PID. Test avec un vrai exec.

---
## TASK-049: Adresse publique du manager : utilisée quand l'adresse privée ne répond pas
**Priority:** P2 | **Tags:** sync, agent
**Updated:** 2026-12-22 01:56

Demande du 22/12/2026 : le manager a deux adresses (privée, publique), connues de chaque client ; le lanceur prend la publique si la privée ne répond pas. Rien en tâche de fond.

### Plan

- Fait (agent 22) : `public` dans `PUT /v1/saves/manager`, `manager_public` dans `/v1/info`.
- `internal/savesync/dialer.go` : choix de l'adresse à la connexion, certificat vérifié avant toute requête (ni jeton envoyé à une autre machine, ni envoi rejoué).

---
## TASK-048: Journal de l'agent : date, raison des refus, taille bornée
**Priority:** P3 | **Tags:** agent
**Updated:** 2026-12-22 00:50

Audit du 22/12/2026. agent.log n'a ni date ni raison : 2 920 refus 409 sur GET /v1/saves/tar inexpliqués. Il n'est jamais tronqué.

### Plan

Fait : ligne datée avec la raison d'un refus, sans jeton ni paramètres, caractères de contrôle neutralisés. Au-delà de 5 Mio, journal recopié en `.old` puis vidé par l'agent lui-même (il tourne des semaines), et au lancement pour l'icône. Trouvé en route : `statusRecorder` sans `Unwrap`, donc avec la trace active les 10 min accordées aux transferts n'étaient pas posées (60 s à la réception) ; corrigé et testé.

---
## TASK-047: agent.json et sync.json : écritures simultanées sans perte (association, dossiers, synchro auto)
**Priority:** P3 | **Tags:** agent, sync
**Updated:** 2026-12-22 00:50

Audit du 22/12/2026. Chaque écriture relit le fichier, le change et le réécrit, sans verrou commun entre les routes de l'agent, la ligne de commande et l'icône : la dernière écriture efface l'autre (une association peut disparaître).

### Plan

Fait : `filetree.WithLock` (flock sur `<fichier>.lock`), `updateConfig` (agent.json) et `savesync.UpdateConfig` (sync.json) relisent, changent et écrivent sous verrou ; toutes les écritures partielles y passent (agent, ligne de commande, icône). Pas d'attente réseau sous verrou : `--sync wsq://…` enregistre l'identifiant, échange, puis ajoute la machine. Tests d'écritures simultanées, en échec sans verrou exclusif.

---
## TASK-046: Réception d'une sauvegarde : ne jamais perdre la partie locale si le remplacement échoue
**Priority:** P1 | **Tags:** sync, sauvegardes
**Updated:** 2026-12-22 00:50

Audit du 22/12/2026. `replaceFromArchive` (internal/savesync/sync.go) supprime les fichiers locaux du périmètre avant de mettre en place ceux de l'archive, sans retour arrière. Reproduit : dossier vide `slot/` ici, fichier `slot` dans l'archive : le renommage échoue, la partie locale a disparu, et l'agent répond « archive refusée ».

### Plan

Fait : `replaceFromArchive` met les anciens fichiers de côté (rename) puis place les nouveaux ; toute erreur remet les anciens. Retour arrière impossible : dossier `.wsq-sync-*` gardé et nommé dans l'erreur. Un dossier vide à la place d'un fichier reçu est retiré. Vaut aussi pour les dossiers déclarés et Switch. 3 tests (`sync_replace_test.go`), en échec sans le correctif.

---
## TASK-045: Écran noir sous gamescope (Big Picture) avec Proton-CachyOS par umu
**Priority:** P1 | **Tags:** bug, steamdeck, proton
**Updated:** 2026-12-21 00:43

**Constat (21/12/2026, Steam Deck) :** depuis que les jeux passent sous Proton-CachyOS par umu (TASK-042), tous les jeux restent sur un écran noir en Big Picture (MADiSON, Silent Hill Townfall) ; sur le bureau ils s'affichent. Le jeu tourne (menu atteint) mais gamescope détruit chaque swapchain aussitôt créée : environ 3 000 en 20 s dans le journal (`[Gamescope WSI] Creating swapchain…` puis `xwm: waylandres but no win`), ensuite plus rien n'est affiché. Fenêtre en cause : une fenêtre enfant 1280×800 du jeu sur l'Xwayland :1.

**Contournement validé :** `ENV=ENABLE_GAMESCOPE_WSI=0` ajouté à `~/.config/wsquashfs/defaults.autorun` du Deck (copie d'avant : `defaults.autorun.avant-wsi`). MADiSON s'affiche, plus aucune erreur gamescope.

**À faire :**
- sous gamescope (variable `GAMESCOPE_WAYLAND_DISPLAY` ou `STEAM_GAMESCOPE_*` présente), poser `ENABLE_GAMESCOPE_WSI=0` pour un prefix Proton lancé par umu, sauf si un `ENV=` le définit déjà ;
- vérifier l'effet sur le HDR et la limite d'images de Steam (la couche WSI les gère) ;
- test ; essai réel sur le Deck, puis retirer la ligne du `defaults.autorun` du Deck ;
- documenter (README, réglages).

### Plan

Fait (21/12) :
- Cause : sous gamescope, Proton-CachyOS pose l'image sur une fenêtre X enfant que gamescope rejette (« waylandres but no win », ~3 000 swapchains en 20 s) → écran noir. `ENABLE_GAMESCOPE_WSI=0` affiche l'image mais délave les couleurs (Deck OLED, HDR) : écarté.
- Essais sur le Deck : GE-Proton (MADiSON, Silent Hill) et UMU-Proton (Silent Hill) affichent bien, Silent Hill en HDR10.
- `gamescopeProton` (runners.go) : sous gamescope (`GAMESCOPE_WAYLAND_DISPLAY`), Proton-CachyOS choisi par défaut → dernier GE-Proton (choix de l'utilisateur : plus fiable sur le Deck, pas de DualSense dessus), sinon UMU-Proton. Bureau, SteamBox (KWin), `PROTON=` et `--wine` inchangés.
- Suite (FF VII Rebirth ne démarrait plus sous UMU-Proton) : protonfixes d'UMU-Proton 11.0-2e plante sur un GAMEID sans tiret → `umuGameID` donne `umu-<numéro>` quand ce bug est détecté.
- Tests `gamescope_test.go`, `TestUmuGameIDBrokenProtonfixes`, README. Contournement et surcharges d'essai retirés du Deck.

---
## TASK-044: Synchro : règle de la taille de la partie dans decideSync (agent 21)
**Priority:** P0 | **Tags:** sync, sauvegardes, bug
**Updated:** 2026-12-20 23:21

Suit TASK-038 du manager (cas Professor Layton, 20/12/2026). La doc disait « la plus lourde gagne », mais `decideSync` tranchait par la date seule quand aucun des deux côtés n'avait d'état.

Fait (21/12) : `decideSync(local, remote syncSide)` suit `contract/cases/sync-decisions.yaml` (règle de la taille ; taille inconnue → conflit ; une copie sans partie ne remplace jamais une partie). `IsNoiseFile` et `Target.Game` mesurent la partie sans journaux ni caches (`contract/cases/save-noise.yaml`, mêmes valeurs que le manager sur l'archive). La liste de l'agent donne `game_size`, `game_newest`, `game_content` (agent et contrat 21). `AutoAfterGame` n'envoie rien quand la copie n'a pas de partie. Tests : contrat, mesure, règle de la taille, liste, envoi à la sortie ; lint vert.

Reste : publier (push sur main = release) après accord de l'utilisateur.

---
## TASK-042: umu-run introuvable hors du PATH : le Deck lance sous wine-tkg au lieu de Proton
**Priority:** P1 | **Tags:** bug, steamdeck, proton
**Updated:** 2026-12-20 22:01

**Constat (20/12/2026, Steam Deck) :** « umu-run absent, prefix créé par wine-11.21-staging-tkg-amd64 au lieu de Proton ». Or `~/.local/bin/umu-run` existe (lien vers `~/.local/share/wsquashfs/umu/umu-run`, umu 1.4.4), comme UMU-Proton, GE-Proton et proton-cachyos.

**Cause :** `findUmuRun` ([runners.go:181](cmd/wsquashfs-launcher/runners.go#L181)) ne cherche que dans le PATH et chez Heroic. Le PATH de Steam et de Plasma sur le Deck n'a pas `~/.local/bin`. Le préfixe Wine créé alors reste ensuite (« prefix Wine déjà créé… gardé »).

**À faire :**
- chercher aussi dans le dossier d'installation de `--setup` (`umuInstallDir`, internal/setup) ;
- message juste quand umu est trouvé mais aucun Proton ne l'est (l'avertissement actuel confond les deux cas) ;
- `--doctor` : même recherche ;
- vérifier les autres outils cherchés seulement dans le PATH ;
- sur le Deck, relancer Professor Layton après `--clear` : il doit passer sous Proton. Le jeu marche sous Proton sur SteamBox, ce qui réglerait probablement aussi la tâche du bootstrapper EOS.

### Plan

- `findUmuRun` : PATH, puis `~/.local/share/wsquashfs/umu/umu-run` (celui de `--setup umu`), puis Heroic ; `--doctor` en profite.
- Avertissement juste quand umu est là mais aucun Proton (« aucun Proton installé »).
- Autres outils cherchés dans le PATH relus : tous fournis par le système, umu seul concerné.
- Tests `TestFindUmuRunSetupDir` (rouge avant correction) et `TestFindUmuRunPathFirst`.
- Essai réel sur le Deck (binaire de test, PATH de Plasma, sauvegardes jetables) : Professor Layton sous proton-cachyos via umu, commande d'origine, jeu en marche à 170 s.
- Reste sur le Deck, une fois le lanceur publié : `--clear` de Layton pour quitter le préfixe wine-tkg déjà créé.

---
## TASK-038: Agent 20 : raccourcis Steam des jeux installés (/v1/steam)
**Priority:** P2
**Updated:** 2026-12-20 21:04

Ajouter, mettre à jour et retirer le raccourci Steam d'un jeu installé, avec ses images, sans toucher aux autres raccourcis. Steam ouvert : demande gardée et appliquée à sa fermeture ; redémarrage sur demande.

### Plan

- Fait : `internal/steam` (shortcuts.vdf, compte, images, processus, collection) et routes `/v1/steam*` (agent 20), contrat et `docs/agent.md`.
- Jamais d'écriture Steam ouvert : demande gardée, faite à sa fermeture ou par le redémarrage ; fichiers sauvegardés, forme inconnue laissée intacte.
- Collection « WSquash » comme Steam : nom dans le fichier du compte, jeux non-Steam dans localconfig.vdf.
- Essai réel validé par l'utilisateur le 20/12 (version 2026.12.19-25-391e020).

---
## TASK-039: Mise à jour des Tools : dire ce qui a changé ou non
**Priority:** P2
**Updated:** 2026-12-19 11:24

La notification du menu « Tools » dit « umu : terminé » que l'outil ait été mis à jour ou non, et `--setup <outil>` finit toujours par « Installation terminée ».

Attendu : par outil, l'ancienne et la nouvelle version, « déjà à jour », ou « GitHub ne répond pas ».

### Plan

- `tray.go` : versions lues avant et après chaque `--setup` ; notification « ancienne → nouvelle », « déjà à jour (version) », « non vérifié » si GitHub ne répond pas ; titre avec le nombre de mises à jour et d'échecs.
- Versions lues là où `--setup` installe, pas chez Heroic.
- `--setup <outil>` dans un terminal : « Déjà à jour » au lieu de « Installation terminée » quand rien n'a changé.
- Tests : `TestRunnerReport`, `TestToolVersions`.

---
## TASK-037: Agent 19 : version des jeux installés dans /v1/games/list
**Priority:** P2
**Updated:** 2026-12-19 01:48

`GET /v1/games/list` donne `version` (`GAME_VERSION`) pour chaque image et dossier `*.pc` du dossier d'installation, pour que le manager dise si le client est à jour.

### Plan

- Contrat 19 : `version` facultatif dans `games` et `folders`, `versions` au premier niveau ; copié dans le manager.
- `internal/agent/versions.go` : lecture en arrière-plan, une image à la fois, gardée tant que taille et date (image, `.autorun`, `autorun.cmd`) n'ont pas changé.
- Champ absent tant que la version n'est pas lue, `""` si elle n'est pas renseignée.
- Tests Go avec `-race` réussis ; `tests/run-tests.sh` laissé à la CI (pas de FUSE dans l'environnement de dev), qui publie ensuite la release.

---
## TASK-014: Intégration continue, distribution par les Releases GitHub, docs à jour
**Priority:** P2
**Updated:** 2026-12-18 16:29

Pas de CI ; `make lint` ignore internal/ ; binaire de 14 Mo committé 177 fois ; docs périmées (agent 11, lipgloss seule dépendance) ; worktree d'agent du 12/11 oublié.

### Plan

- CI : analyse et tests Go, scénarios shell (FUSE et overlay noyau obligatoires), puis release si tout passe.
- `--update` et install.sh lisent les releases ; le binaire n'est plus versionné.
- Premier passage complet : release 2026.12.18-20-8d2ad3c.
- À savoir : un lanceur d'avant les releases ne se met plus à jour seul, le réinstaller avec install.sh (Deck non vérifié, injoignable le 18/12).

---
## TASK-032: --trial répond toujours « busy » quand le tray tourne
**Priority:** P2 | **Tags:** trial, bug
**Updated:** 2026-12-18 16:26

`wsquashfs-launcher --trial <jeu>` renvoie `"error": "busy"` alors qu'aucun jeu ne tourne, dès que `--tray run` est actif (toujours le cas dans SteamBox).

**Constat (18/12/2026, SteamBox) :** seuls `--tray run` et `--agent run log` tournaient ; l'essai a été refusé aussitôt.

**Cause probable (lecture du code) :** `launchesGame` (`cmd/wsquashfs-launcher/trial.go`) liste les actions qui ne lancent pas de jeu. `agent` y figure, pas `tray` : `launcherRunning()` prend donc le tray pour un jeu en cours.

**À faire :**
- vérifier le nom d'action que `parseArgs` donne à `--tray run`, puis l'ajouter à la liste ;
- vérifier si d'autres actions sans jeu manquent aussi ;
- ajouter un test : `--tray run` n'est pas un jeu, un lancement normal en reste un ;
- vérifier dans SteamBox que `--trial` démarre avec le tray actif.

### Plan

- `launchesGame` : `--tray`, `--stop` et `--complete` ne comptent plus comme un jeu ; tests ajoutés.
- Vérifié dans SteamBox, icône active (image inexistante) : l'ancien lanceur répond « busy », le nouveau passe ce contrôle.

---
## TASK-036: --stop et « Quitter » ne voient pas un jeu lancé par le nom court ws
**Priority:** P3 | **Tags:** tray, bug
**Updated:** 2026-12-18 15:30

`isLauncherPID` (`cmd/wsquashfs-launcher/endwatch.go`) cherche « wsquashfs-launcher » dans argv[0]. Lancé par le lien `ws`, argv[0] vaut `ws` : `readStopPid` croit le fichier PID périmé et l'efface. `--stop` répond « Pas de partie en cours », et « Quitter : <jeu> » ne s'affiche pas dans l'icône.

**Reproduit le 18/12/2026** avec un processus factice lancé par un lien `ws`.

**À faire :** s'appuyer aussi sur `/proc/PID/exe`, comme `isLauncherExe` (`trial.go`) ; ajouter le test.

### Plan

- `isLauncherPID` reconnaît aussi le lanceur à son exécutable (`isLauncherExe`).
- Test avec un vrai processus lancé par un lien `ws`, et un `ws` étranger refusé.

---
## TASK-035: Fin de partie : envoi des sauvegardes sans limite de durée si le manager se fige
**Priority:** P2 | **Tags:** sync, bug
**Updated:** 2026-12-18 15:30

`Client.Send` (`internal/savesync/sync_http.go`) n'a pas de délai sur l'envoi du corps : `ResponseHeaderTimeout` ne compte qu'une fois le corps parti. Un manager qui accepte la connexion puis ne lit plus bloque `AutoAfterGame`, donc la sortie du jeu : image montée et verrou tenu.

**Reproduit le 18/12/2026 :** serveur de test qui ne lit pas le corps, sauvegarde de 40 Mo, délai d'en-têtes à 1 s : toujours bloqué après 15 s.

**À faire :** couper un envoi qui n'avance plus (délai d'inactivité plutôt que durée totale, une grosse sauvegarde sur un réseau lent doit passer) ; ajouter le test.

### Plan

- `sync_stall.go` : un échange sans aucune donnée pendant 30 s est coupé, à l'envoi comme à la réception ; un transfert lent qui avance passe.
- Machine figée dite injoignable : la partie se termine, la sauvegarde reste ici.
- Tests : envoi figé, réponse figée, transfert lent non coupé.

---
## TASK-034: Renommage d'un jeu : contexte incomplet (mode copy, jeu avec numéro Steam)
**Priority:** P2 | **Tags:** agent, sauvegardes, bug
**Updated:** 2026-12-18 15:30

Deux défauts reproduits le 18/12/2026 par des tests jetables (`RenameContext`, `internal/savesync/rename.go`) :

- **Mode copy (sans FUSE) :** `cacheDir/wine/<clé>` et `cacheDir/copy-users/<clé>` ne suivent pas le renommage. Les sauvegardes restent sous l'ancienne clé et le jeu renommé n'en voit aucune.
- **Jeu avec numéro Steam :** la clé ne change pas, mais `saves/.images/<clé>` garde l'ancien chemin. `gameImage` ne retrouve pas l'image : `--list` ne montre plus le jeu, et `--clean`, lancé avant le prochain lancement, retire le prefix si aucune sauvegarde n'est reconnue. SteamBox : 8 contextes sur 126 ont un numéro Steam.

**À faire :** déplacer aussi ces dossiers (avec annulation en cas d'échec), mettre `.images/<clé>` à jour avec le nouveau chemin, ajouter les deux tests.

### Plan

- Renommage : la copie de travail du mode copy, sa mise de côté et `.images/<clé>` suivent la nouvelle clé, avec annulation ; collision refusée avant tout déplacement.
- `RenameImageRecord` : chemin d'image mis à jour après le renommage du fichier (jeu avec numéro Steam, stockage partagé).
- 5 tests Go, dont la route de l'agent.

---
## TASK-033: Scénarios shell en échec depuis la règle de nommage
**Priority:** P1 | **Tags:** tests
**Updated:** 2026-12-18 15:14

`tests/run-tests.sh` échoue depuis la règle de nommage du 12/12/2026 (dernier passage conforme : 3f00723, 171 + 9 scénarios).

**Cause :** le harnais cherche encore les anciens noms (`saves/Solo Game`, `locks/Old32.lock`) au lieu des clés (`windowssologame`, `windowsold32`). Les scénarios « jeu en cours », « verrouillé » et « sauvegarde après ménage » ne vérifient donc plus rien.

**À faire :**
- adapter le harnais aux clés avant de régénérer les références ;
- relire les écarts scénario par scénario : aucune régression ne doit être validée par `--update` ;
- vérifier par mutation que les scénarios de protection échouent bien sans la protection.

### Plan

- Harnais adapté aux clés (saves, cache, verrous, identités) ; `lock_state` signale un verrou absent.
- Deux régressions du lanceur trouvées et corrigées : `--sync "<nom affiché>"` ne reconnaissait pas le jeu ; `--save`, `--clear` et `--erase` visaient un homonyme sans sauvegarde (copie installée hors de roms/). `KeyAmong`, `savedKey`, 3 tests Go.
- Références régénérées après relecture par scénario : 171 + 9 conformes dans SteamBox.
- Mutation (verrou et jeu en cours ignorés) : 12 scénarios échouent, comme attendu.
- Reste : la CI ne lance pas ces scénarios ; les routes de l'agent gardent `NameKey` seul (homonymes) ; `--sync "<nom>"` ne cherche pas un nom connu seulement de l'autre machine.

---
## TASK-030: Steam Deck mode Bureau : le jeu s'ouvre dans une petite fenêtre
**Priority:** P2 | **Tags:** bug, steamdeck
**Updated:** 2026-12-12 16:44

Sur le Steam Deck **en mode Bureau** (KDE Plasma), un jeu lancé par le lanceur s'affiche dans une petite fenêtre au lieu du plein écran. En Big Picture, le même jeu s'affiche normalement. Seul le Deck est concerné.

À examiner :
- Les réglages d'affichage passés à Wine/Proton : bureau virtuel, `winecfg` (taille du bureau), clés `Explorer\Desktops` du prefix, variables `WSQUASHFS_*`, et le modèle de défauts du manager pour cette machine. L'agent connaît le modèle « Valve Jupiter/Galileo » depuis l'agent 13.
- Le comportement de umu/Proton sous Big Picture et sous Plasma/KWin : ce qui fait le plein écran dans un cas et pas dans l'autre.
- La définition de l'écran du Deck (1280×800) face à la résolution que le jeu choisit.
- La mise à l'échelle Plasma sur le Deck, et Wayland ou X11 en mode Bureau.

Reproduire sur le Deck en mode Bureau, relever le journal du lancement, et comparer avec le même jeu en Big Picture.

### Plan

Fait :
- Cause : en mode Bureau (Plasma Wayland, SteamOS 3.8+), Wine TkG 11 prend winewayland.drv, qui lit mal la dalle tournée (800×1280) ; Unity retient 800×800 (même bug signalé chez Unity). Gamescope l'étire en Big Picture.
- Vérifié sur le Deck (Songs of Silence) : WAYLAND=0 → fenêtre 1280×800, plein écran confirmé.
- Correctif : WAYLAND=0 dans le profil Portable quand la machine est une Steam Deck (manager 9c65ade) ; ajouté au defaults.autorun du Deck. Lanceur inchangé.
- Un jeu qui a déjà retenu une mauvaise taille la garde (option du jeu ou clés Screenmanager Resolution).

---
## TASK-029: Agent joignable en Big Picture sur le Steam Deck
**Priority:** P3 | **Tags:** agent, steamdeck
**Updated:** 2026-12-12 16:24

En Big Picture, l'agent du Deck n'est pas joignable : le manager reçoit « Connection refused » sur le port 8790, alors que le Deck est bien sur le réseau. En mode Bureau, l'agent répond normalement, une à deux minutes après l'ouverture de la session.

Constaté le 2026-12-12 : toujours injoignable après plusieurs minutes en Big Picture.

Cause probable, à confirmer sur le Deck :
- L'agent est démarré par l'icône de notification (`trayEnsureAgent`).
- Cette icône n'est lancée qu'à l'ouverture d'une session de bureau, par `~/.config/autostart/wsquashfs-launcher-tray.desktop`.
- En Big Picture, ni l'icône ni l'agent ne tournent. À vérifier sur le Deck (`ps`, journal tray.log / agent).

Piste : démarrer l'agent par un service systemd **utilisateur**, facultatif et activé seulement sur le Deck.
- Contrepartie : le port est ouvert dès le démarrage. L'installation l'évite aujourd'hui (`RemoveAgentUnits` retire les anciennes unités), donc l'activation doit rester un choix explicite, et `--setup` ne doit pas retirer cette unité facultative.
- Il faut éviter d'avoir deux agents en même temps (icône et service) : voir `agentSrv().Running()`.
- Le Deck est presque toujours hors ligne : quand il est injoignable, c'est reporté, jamais compté comme un échec.

### Plan

Fait (248b16b, publié en 96ada1f) :
- `--agent on|off` : service systemd utilisateur `wsquashfs-launcher-agent.service` (`--agent run log`, Restart=on-failure), refusé sans systemd utilisateur (sonde show-environment, rien d'écrit).
- Service installé : `--agent` / `--agent stop` (donc l'icône) passent par `systemctl --user start|stop` ; sans service, comportement inchangé (SteamBox, aibox).
- `--agent run` sort en code 0 si un agent tourne déjà ; `--agent status` signale le service.
- Vérifié sur le Deck : joignable depuis le manager en Big Picture après redémarrage (build f05f9e1a3140).

---
## TASK-031: Retirer le code de migration vers les noms techniques (tous les clients migrés)
**Priority:** P3 | **Tags:** nettoyage, sauvegardes
**Updated:** 2026-12-12 16:00

Tous les clients sont passés aux noms techniques le 2026-12-12 : SteamBox, aibox et le Steam Deck, vérifiés depuis le manager. Aucun ancien nom ne reste en dehors des entrées `switch:`/`dossier:`, qui ne passent pas par la règle des clés. Le passage d'un ancien nom (nom affiché) à la clé n'a donc plus d'utilité.

À faire **après la fin des tests de migration**.

Code à retirer ou à simplifier dans `internal/savesync/gamekey.go` :
- `oldNames`, `migrateTo`, `contextMoves`, `moveContext`, `otherGame`, `newestOf`, `hasData`, et la partie de `ContextKey`/`resolveKey` qui les appelle ;
- dans `KeyOf`, le repli « contexte pas encore migré, servi sous le nom que la liste a donné » ;
- les tests qui s'y rapportent, et les mentions dans la doc (docs/, README).

Attention : **garder la règle de nommage** elle-même (`TechName`, identité `saves/.games/<clé>.json`, `NameKey`, `SystemOf`, changement de numéro Steam). Ne retirer que le passage ancien nom → clé.
- Vérifier aussi `cmd/wsquashfs-launcher/image.go`, qui contient des références à la migration.
- Le changement de nom d'une image (casse, tiret) doit continuer de retrouver son contexte.

Le manager a sa propre tâche pour la même raison (saves_migrate).

### Plan

Fait (branche chore/retrait-migration, bbbc883 + f9b9d22, non publié) :
- `ContextKey` ne renomme plus rien. On a retiré `migrateTo`, `oldNames`, `otherGame`, `moveContext`, `contextMoves` et leurs aides, ainsi que `Env.ImageSystem`.
- `KeyOf` disparaît : `NameKey` le remplace pour l'agent et la synchro. `gameLockKey` est fusionné dans `gameKey`.
- On garde TechName, l'identité, le numéro Steam, NameKey et SystemOf.
- Tests :
  - TestContextKeyLeavesOldNames a d'abord échoué sur l'ancien code (rouge), puis passe ;
  - 13 tests de migration retirés ;
  - les notes testées sont maintenant celles du conflit de numéro.
- go vet, gofmt et go test ./... sont verts.
- README, docs/agent.md et contract/agent-api.yaml mis à jour (copie identique dans le manager).
- Les agents des clients gardent la migration jusqu'à la prochaine publication, sans effet puisque tout est déjà migré.

---
## TASK-028: Règle de nommage : sauvegardes au nom technique (lanceur, agent 17)
**Priority:** P1
**Updated:** 2026-12-12 14:03

Renommer une image ou un dossier .pc (retouche de forme) sans perdre son contexte. Spec : wsquashfs-manager/docs/superpowers/specs/2026-12-12-regle-de-nommage-design.md ; plan : …/plans/2026-12-12-regle-de-nommage.md (tâches 1 à 4).

### Plan

Fait (branche feat/regle-nommage, 13 commits) : `TechName` + table `tech` (names.yaml, kana voisé gardé, minuscules finales) ; gamekey.go (identité saves/.games, `ContextKey` numéro Steam → clé → clé<numéro>, migration idempotente sans effacement, clé en place jamais renommée, arcade/PC séparés) ; lancement et commandes par clé, numéro Steam lu avant montage, `neighborFile` (ambigu ou voisin d'une autre image → aucun) ; agent 17 (name = dossier, la clé une fois migré ; label ; appid ; noms d'affichage acceptés). go test/vet/gofmt verts. Non publié.

---
## TASK-027: Agent 16 : suppression définitive des sauvegardes (DELETE /v1/saves/tar?discard=1)
**Priority:** P1
**Updated:** 2026-12-12 02:33

Pour les archives de sauvegardes du manager : suppression sans archive de sécurité, et suppression des archives d'effacement existantes du jeu. Plan : ../wsquashfs-manager/docs/superpowers/plans/2026-12-12-archives-sauvegardes.md (Task 1). Branche feat/archives-sauvegardes.

### Plan

Fait (commit a446d23, branche feat/archives-sauvegardes ; non publié) :
- DELETE /v1/saves/tar?discard=1 : pas de copie de secours, et les archives d'effacement existantes du jeu sont retirées (réponse `dropped`).
- dropBackups(name) par nom exact ; agentVersion 16 ; contrat et docs/agent.md à jour.
- Tests : TestSyncDeleteSavesDiscard, TestSyncDeleteDiscardNothingSaved, TestDropBackups.

---
## TASK-026: Icône : « Ouvrir le manager » par le portail du bureau
**Priority:** P2
**Updated:** 2026-12-11 03:04

Le lien dépend de l'environnement de l'icône : relancée sans `KDE_SESSION_VERSION`, `xdg-open` appelle `kfmclient` (absent), sort en code 0 et rien ne s'affiche (SteamBox et aibox, 11/12). Le portail OpenURI (D-Bus) tourne dans la session et convient à KDE, GNOME et XFCE.

### Plan

- `openURL` (`tray_url.go`) : portail `org.freedesktop.portal.OpenURI`, résultat attendu par le signal Response ; `xdg-open` en secours, échec rapide rendu en notification
- Tests : faux portail sur un bus privé (sautés sans dbus-daemon, passés dans SteamBox), faux `xdg-open` ; essai réel sur aibox sans `KDE_SESSION_VERSION`
- Limite : `xdg-open` peut sortir en code 0 sans avoir rien ouvert

---
## TASK-025: Icône : seulement les derniers jeux lancés
**Priority:** P3
**Updated:** 2026-12-11 01:47

Le sous-menu « Jeux » proposait jusqu'à 40 jeux connus, même jamais lancés ici.

### Plan

- Sous-menu « Derniers jeux » : les 15 derniers lancés sur la machine, lus dans `savesDir/.images` (et non plus `knownGames`) ; un clic lance le jeu ; grisé sans jeu lancé
- « Copier les sauvegardes » retiré de l'icône (synchro par le manager) ; `--save` reste en ligne de commande
- Compteur et ligne « … N autres » retirés ; `--list` garde la liste complète

---
## TASK-024: FSR4 : message faux de --setup, DLL introuvable ; menu « Tools » avec OptiScaler
**Priority:** P2
**Updated:** 2026-12-11 01:29

`--setup` dit « aucun proton-cachyos installé » alors qu'il l'est : proton-cachyos n'embarque plus `amdxcffx64.dll`, il la télécharge lui-même au lancement (protonfixes). La copie du lanceur ne sert qu'aux jeux sous Wine. Dans l'icône, sous-menu « Mettre à jour » : « Proton et umu » devient « Tools » et met aussi OptiScaler à jour.

### Plan

- `--setup fsr4` et étape AMD de `--setup` : `amdxcffx64.dll` prise dans le cache de Proton, sinon à la source de Proton (loathingkernel.github.io/proton-upscalers), MD5 vérifié, version installée gardée hors ligne ; recherche dans proton-cachyos retirée
- Sous Proton, `FSR4=1` → `PROTON_FSR4_UPGRADE=1`, plus d'avertissement faux
- Icône : « Mettre à jour » › « Lanceur » et « Tools » (umu, Proton installés, OptiScaler s'il est installé)
- Essai réel : téléchargement dans SteamBox (HOME jetable), messages sur aibox

---
## TASK-023: Agent : lister les jeux de tous les systèmes du dossier roms déclaré
**Priority:** P1
**Updated:** 2026-12-10 22:40

SteamBox déclare `/userdata/roms`, mais `GET /v1/games/list` ne rend que le dossier d'installation (`win`). Dans le manager, SteamBox sélectionné n'affiche donc pas les jeux de segaalls, adrenaline, exaarcadia et pinballfx3, alors que le dossier est le même.

### Plan

- Agent 15, others.go : `GET /v1/games/list` rend aussi `system` et `others` (jeux des autres sous-dossiers directs du dossier roms déclaré).
- Relus sur événement seulement (première demande, dossiers changés, `?refresh=1`), 2 s d'attente au plus.
- Manager : présence comparée par système et nom ; installation et désinstallation limitées au dossier d'installation.

---
## TASK-022: Cache de shaders NVIDIA : taille bornée
**Priority:** P2
**Updated:** 2026-12-10 21:49

`__GL_SHADER_DISK_CACHE_SKIP_CLEANUP=1` : le pilote ne nettoie jamais, 27 Go sur SteamBox.

### Plan

- shadercache.go : au-delà de 20 Gio, les caches d'application les plus anciennement écrits sont retirés, jamais ceux des 14 derniers jours ; à la fin d'une partie (NVIDIA) et à `--clean`.
- Essayé sur une copie factice du cache de SteamBox : 27,2 → 20 Go, 6 caches retirés, les deux gros récents gardés.

---
## TASK-021: Agent : dossiers de jeux hors de HOME acceptés, recherche sans bloquer les requêtes
**Priority:** P1
**Updated:** 2026-12-10 21:49

Depuis le passage de SteamBox à `/userdata`, `GET /v1/games/list` répond 400 : le dossier d'installation doit être sous HOME, et la ludothèque n'y est plus. La recherche du dossier (toutes les 10 min) se fait pendant une requête, verrou tenu : 12 % des `/v1/info` au-dessus d'une seconde, jusqu'à 7 min avec la ludothèque du NAS.

### Plan

- L'agent n'installe que dans un dossier `roms` déclaré en local ; dossier absent : refus, rien n'est créé.
- Recherche du dossier à part, sans verrou ni minuterie : elle ne repart qu'à un événement (démarrage, roms changés, dossier disparu, liste demandée sur un dossier vide).
- `--setup roms DOSSIER...`, appliqué sans redémarrer.
- Contrat et aide du manager à jour. Deck à vérifier quand il sera allumé.

---
## TASK-020: Icône : aucun signal D-Bus au repos, reprise après la perte du bus
**Priority:** P1
**Updated:** 2026-12-10 21:05

`refresh()` renvoie toutes les 10 s toutes les entrées du menu, même inchangées (35 s au repos : 357 LayoutUpdated sur aibox, 828 sur SteamBox). Une fois coupée du bus, l'icône ne se reconnecte pas et écrit des erreurs en boucle. Lien avec le bureau figé d'aibox (dbus-broker) : non prouvé.

### Plan

- tray_item.go : seuls les changements partent ; tray_bus.go : perte du bus, attente puis relance (« --tray run resume »), abandon après 2 min sans bus.
- Aibox, vrai Plasma, 35 s au repos : 357 LayoutUpdated avant, 0 après.
- Gel reproduit (3/3) sur un dbus-broker privé : client figé + signaux empilés → clients actifs coupés au quota réel de 264 Mio. Client figé du 9 et du 10/12 non identifié.

---
## TASK-019: NTSYNC dans SteamBox : module de l'hôte et /dev/ntsync
**Priority:** P3
**Updated:** 2026-12-10 15:38

Les runners (GE-Proton, proton-cachyos, UMU-Proton, wine-tkg) savent utiliser NTSYNC ; /dev/ntsync manque dans SteamBox. À régler sur l'hôte Unraid et le conteneur, rien dans le lanceur.

### Plan

- Hôte : module chargé (/boot/config/go), device /dev/ntsync ajouté au conteneur le 10/12.
- Vérifié dans SteamBox : /dev/ntsync ouvert par wine-tkg, proton-cachyos 11 et GE-Proton 11-17.
- Procédure : SteamBox/docs/deploiement-unraid.md.

---
## TASK-018: Réglages FPS_LIMIT, DXVK_HUD, GXVK et WAYLAND (lanceur et manager)
**Priority:** P2
**Updated:** 2026-12-10 13:57

Options de Batocera absentes du lanceur : limite d'images par seconde, affichage DXVK, Glide par GXVK, pilote Wayland ou X11. Clés à proposer aussi dans wsquashfs-manager.

### Plan

Fait : display.go (FPS_LIMIT, DXVK_HUD, WAYLAND, GXVK), --setup gxvk, variables WSQUASHFS_*, --show, README, manager. Variables et liens vérifiés avec wine-tkg et proton-cachyos ; 171 + 9 scénarios OK. Non essayés à l'écran : limite d'images dans un jeu, rendu GXVK (aucun jeu Glide).

---
## TASK-017: ENV= : valeurs entre guillemets avec espaces, comme Batocera
**Priority:** P3
**Updated:** 2026-12-10 13:57

ENV=DXVK_CONFIG="dxgi.maxFrameRate = 60" est coupé aux espaces et garde son guillemet.

### Plan

Fait : splitEnv et unquoteEnv (layers.go), guillemets simples ou doubles, conservés par la fusion des couches ; même règle dans le manager.

---
## TASK-016: Proton : numéro Steam du jeu (GAMEID) lu dans steam_appid.txt
**Priority:** P2
**Updated:** 2026-12-10 13:57

GAMEID vaut toujours umu-default : les correctifs Proton par jeu ne s'appliquent pas (God of War Ragnarök, Dawn of War DE, FF7 Rebirth).

### Plan

Fait : steamid.go lit steam_appid.txt (480 ignoré, numéros contradictoires écartés). GAMEID=<id> si le Proton a un correctif pour ce jeu, sinon umu-<id>. Vérifié avec proton-cachyos : SteamDeck=1 posé pour 2322010. Limite : avec le numéro seul, umu annonce SteamAppId=0 au jeu.

---
## TASK-015: Wine direct : dossiers du profil dans le prefix, pas dans le HOME
**Priority:** P1
**Updated:** 2026-12-10 13:57

wineboot relie Documents, Desktop, Downloads… du profil aux dossiers du HOME : sauvegardes hors de saves/, non synchronisées, communes à tous les jeux. 19 jeux concernés sur SteamBox (10/12). Batocera (.pc/.wine) et Proton ont de vrais dossiers.

### Plan

Fait : fixProfileLinks (prefix.go) remplace par de vrais dossiers les liens absolus du profil ; liens internes et SAVEDIR gardés. Vérifié sur trois images réelles avec wine-tkg. Sans code de migration : Blazing Angels, NFS Most Wanted et Panzer Dragoon copiés à la main du HOME vers saves/.

---
## TASK-013: Agent : verrou du jeu pendant les transferts, clés de commande refusées
**Priority:** P2
**Updated:** 2026-12-10 13:15

`savesGet`/`savesPut` tiennent le verrou du jeu pendant tout le transfert réseau. `PUT /v1/config/defaults` accepte PRE=, ATTACH= et CMD=, exécutés au lancement suivant, contrairement à docs/agent.md.

### Plan

Fait : jeu verrouillé seulement pour lire ou remplacer ses fichiers, transferts bornés à 10 min ; CMD, PRE, ATTACH et ATTACH_PROCESS refusés (422) ; docs et contrat à jour. Version de l'agent inchangée (14).

---
## TASK-012: --setup : garder la version installée si GitHub ne répond pas
**Priority:** P2
**Updated:** 2026-12-10 13:15

API GitHub injoignable : `githubLatestTag` rend une version codée en dur, souvent plus ancienne que celle installée (GE-Proton, UMU-Proton, proton-cachyos, umu, OptiScaler) ; elle est alors téléchargée pour rien.

### Plan

Fait : `githubLatestTag` dit si GitHub a répondu ; sinon GE-Proton, UMU-Proton, proton-cachyos, umu-run et OptiScaler installés sont gardés, avec un message.

---
## TASK-011: Détecter le prefix d'une image sans unsquashfs
**Priority:** P1
**Updated:** 2026-12-10 13:15

`detectImagePrefix` (image.go) prend toute erreur de `unsquashfs -cat` pour « pas de prefix » : sans l'outil, les écritures vont dans `game/` au lieu de `pfx/`, sans message. Lire l'image avec internal/imagefs.

### Plan

Fait : `imagefs.ReadFile` lit prefix et autorun.cmd sans outil externe ; unsquashfs en secours (lzo, lzma) ; image illisible : arrêt avec message.

---
## TASK-010: --clean : garder les scores quand l'image est inaccessible
**Priority:** P1
**Updated:** 2026-12-10 13:15

`pruneOrphanSaves` (clean.go) supprime les sauvegardes d'un jeu dont l'image est introuvable si seul drive_c/users est vide : disque ou NAS non monté, les fichiers de `game/` (scores) sont perdus.

### Plan

Fait : un jeu sans image est gardé s'il a des fichiers dans `game/` ou si le dossier de l'image est absent ou vide ; --list signale l'image inaccessible. Limite : image vraiment retirée et scores écrits dans pfx/ hors users/ : toujours retirés.

---
## TASK-009: --clear : un ménage interrompu ne doit pas perdre les sauvegardes
**Priority:** P1
**Updated:** 2026-12-10 13:15

`keepOnlyUsers` (clean.go) met drive_c/users de côté dans `.users` ; interrompu puis relancé, il commence par supprimer `.users`. Le renommage final n'est pas vérifié.

### Plan

Fait : `restoreUsersAside` remet `.users` en place au --clear, au --erase et au lancement ; deux dossiers présents : refus, rien supprimé ; erreurs de renommage affichées.

---
## TASK-008: Fin de partie : ne pas arrêter un jeu lancé par un nom relatif
**Priority:** P1
**Updated:** 2026-12-10 13:15

`prefixWinProcs` (endwatch.go) ne reconnaît que les argv0 Windows absolus (`X:\…`). Un jeu démarré par son lanceur avec un nom relatif (`game.exe`) n'est pas vu : à la sortie du lanceur, Wine est arrêté après EXIT_GRACE, jeu compris. Reproduit avec Wine réel le 2026-12-10.

### Plan

Fait : processus Wine reconnu par /proc/PID/exe en plus de l'argv0 ; services de Wine par liste de noms, tout autre programme = jeu. Vérifié avec wine-ge 8-26 dans SteamBox (EXIT_GRACE=8) : 45/45 s au lieu de 13, --stop arrête aussi game.exe.

---
## TASK-007: Sauvegardes du profil Public et dossiers .pc listés par l'agent (agent 14)
**Priority:** P1 | **Tags:** sync, agent
**Updated:** 2026-12-08 20:34

007 First Light sauve dans users/Public/Documents/Steam/RUNE : Public était exclu du périmètre (comptes système), donc ni synchronisé ni compté, et --clean pouvait effacer un jeu dont seules les sauvegardes sont dans Public. GET /v1/games/list ne listait pas les dossiers .pc : le manager ne pouvait pas les montrer présents sur un client.

### Plan

Fait : savesync.SharedProfile (« Public ») dans CollectSaveFiles, sous son nom (jamais le token, pas compté dans fileProfiles), accepté par checkSyncEntry ; --clean garde un jeu dont les sauvegardes sont dans Public. GET /v1/games/list : champ folders (dossiers *.pc, nom et date), agent et contrat 14. Tests : TestSyncPublicProfile, TestGamesListFolders, contrat. Les agents < 14 refusent une archive contenant Public : mettre à jour tous les clients.

---
## TASK-006: Tray : mettre à jour Proton et umu en un clic
**Priority:** P2 | **Tags:** tray
**Updated:** 2026-12-08 19:53

Le menu « Mettre à jour » du tray devient un sous-menu : Lanceur (--update) et Proton et umu (--setup umu, proton-cachyos, ge-proton si installé). Refusé pendant qu'un jeu tourne, car le ménage des anciennes versions pourrait retirer le Proton en usage.

### Plan

Fait : « Mettre à jour » est un sous-menu (Lanceur / Proton et umu). Proton et umu lance --setup umu, puis proton-cachyos et ge-proton s'ils sont installés, une notification avec une ligne par composant ; refusé pendant une partie. Tests TestRunnerUpdateSteps et TestRunnerReport.

---
## TASK-005: --update relance l'agent en marche
**Priority:** P2
**Updated:** 2026-12-08 14:53

Le 2026-12-08 sur la SteamBox, `--update` lancé hors du manager a remplacé le binaire, mais l'agent en marche est resté sur l'ancien fichier (supprimé) : pas de matériel détaillé. Seule la mise à jour lancée par le manager (POST /v1/update) relançait l'agent.

### Plan

Fait : `(*Server).RestartRunning` (agent.go) arrête puis relance l'agent en marche, sauf si l'appelant est l'agent (PID parent) ; appelé par `cmdUpdate` après le remplacement. `TestRestartRunning` ; `go test ./...` OK.

---
## TASK-004: Agent : matériel détaillé dans /v1/config (GPU, machine, fsync, composants)
**Priority:** P2 | **Tags:** agent, contrat
**Updated:** 2026-12-08 12:08

Le manager ne reçoit que gpu {nvidia, amd} : impossible de reconnaître un Steam Deck, la génération du GPU (FSR4 = RDNA4, DLSS = RTX), Intel, un portable hybride ou le support fsync. Ajouter `hardware` à GET /v1/config (agent 13), lu dans /sys.

### Plan

Fait : `hardware` dans GET /v1/config (internal/agent/hardware.go) : GPU (fournisseur, ID PCI, intégrée par eDP/LVDS ou Intel, dédoublonnées), machine DMI, fsync (noyau ≥ 5.16), composants dxvk-nvapi et Reflex (mêmes chemins que prefix.go). Agent 13, contrat et docs/agent.md à jour, tests sur faux sysfs (Deck, RX 9070, GTX 1080, hybride, Intel).

---
## TASK-002: OptiScaler : dxgi.dll plante à l'initialisation de Tempest Rising (code 99)
**Priority:** P2 | **Tags:** optiscaler, wine
**Updated:** 2026-12-06 13:31

Constaté le 06/12/2026 : avec OPTISCALER=1 (réglage du dossier `roms/win/_defaults.autorun`), Tempest Rising s'arrête dès le démarrage :

```
→ OptiScaler v0.9.5 : dxgi.dll (menu : Inser) ; fichiers du jeu gardés : amd_fidelityfx_dx12.dll
017c:err:module:loader_init "dxgi.dll" failed to initialize, aborting
017c:err:module:loader_init Initializing dlls for L"S:\\Tempest\\Binaries\\Win64\\Tempest-Win64-Shipping.exe" failed, status e06d7363
✗ Jeu terminé (code : 99)
```

Sans OptiScaler, le jeu démarre. Le jeu tournait avec OptiScaler le 06/12 vers 01 h. Rien n'a changé depuis dans la configuration : `_defaults.autorun` date du 24/11, le binaire OptiScaler du 16/11, l'`OptiScaler.ini` du jeu (couche de sauvegardes) du 05/12 13:54, et le lanceur du 05/12 11:14. Proton est proton-cachyos-11.0-20261015-slr dans les deux cas. SteamBox a été redémarré entre-temps : piste du pilote NVIDIA ou de l'image.

e06d7363 = exception C++ levée pendant le DllMain d'OptiScaler. Pistes :
- relancer avec `LogToFile=true` / `LogLevel=0` dans l'`OptiScaler.ini` du jeu (`~/.local/share/wsquashfs/saves/Tempest Rising/Tempest/Binaries/Win64/`) pour avoir OptiScaler.log ;
- comparer avec un autre jeu sous OptiScaler, pour savoir si tout est touché ou seulement Tempest Rising ;
- vérifier le nvngx.dll / _nvngx.dll recopiés dans system32 au démarrage (13:14:21) et le `FSR4=1` ignoré (pas de carte AMD).

### Plan

Fait (06/12) :
- Cause : OptiScaler 0.9.5 cherche nvngx_dlssd.dll (absente de Tempest) jusqu'à la racine du jeu (repli Unreal de Util::FindFilePath) ; S:\ était aussi la racine du prefix (`pfx -> .`, `dosdevices\z: -> /`) : exception non rattrapée dans DllMain (e06d7363).
- Confirmé en posant les trois DLL à côté de dxgi.dll (le jeu démarre).
- Corrigé par TASK-003 (prefix hors du dossier du jeu) ; OPTISCALER=1 remis dans _defaults.autorun. Ticket amont à poster par l'utilisateur (parcours qui suit les liens, exception dans DllMain).

---
## TASK-003: Préfixe Wine séparé du dossier du jeu (structure standard)
**Priority:** P1 | **Tags:** prefixe, montage, standard
**Updated:** 2026-12-06 13:31

## Constat (06/12, TASK-002)
Pour une image « jeu seul » (jeu à la racine, pas de system.reg) ou un dossier .pc, le lanceur superpose le jeu et le préfixe Wine dans un même dossier (`wine/<jeu>`). Proton crée S:\ sur ce dossier : la racine du jeu est aussi la racine du préfixe (`pfx -> .`, `dosdevices\z: -> /`, `system.reg`…). Steam/Proton, Lutris, Heroic et Batocera (.pc → bouteille à part ; .wsquashfs = préfixe, jeu sous drive_c) ne font jamais ça.
Conséquence vue : OptiScaler 0.9.5 parcourt la racine du jeu pour trouver nvngx_dlssd.dll, tombe dans la boucle `pfx` / `z:` et plante au chargement (e06d7363). Tout outil qui fouille le dossier du jeu peut en faire autant.

Concerné : 131 images « jeu seul » sur 194 et 11 dossiers .pc. Les 63 préfixes empaquetés (format Batocera) sont déjà standard.

## Cible (modèle Proton)
- Jeu : image + couche des fichiers modifiés du jeu, montés seuls (S:\ = le jeu, rien d'autre).
- Préfixe : à part, WINEPREFIX dessus ; `saves/<jeu>/drive_c/users` garde son chemin.
- Pas de migration : l'utilisateur fait un --clear, le préfixe se reconstruit (décision du 06/12).

## À vérifier
savesync, --clean/--clear/--erase, mode copy, mode dossier, --mount, OptiScaler (liens dans le dossier de l'exe), endwatch/prefixInUse, controllers (system.reg), tests/expected.out, README/QUICKSTART/--help.

### Plan

Fait (06/12) :
- `saves/<jeu>` sur le modèle du compatdata de Steam : `pfx/` (prefix, ou couche haute d'une image qui en contient un) et `game/` (couche haute d'un jeu seul / .pc). Le jeu est monté seul (`launch.gamePoint`), WINEPREFIX à part (`launch.winePoint`) : S:\ de Proton ne voit que le jeu.
- Suivent : --clean/--clear/--erase/--save, synchro (`pfx/drive_c/users`), gameInUse/--umount, --exec dans le prefix, README. Aucun code de compatibilité.
- Tests : unitaires OK ; run-tests.sh dans SteamBox (FUSE) : 171 + 9 scénarios, sorties attendues régénérées.
- Réel : Tempest Rising avec OPTISCALER=1 démarre (OptiScaler chargé), fin de partie propre, synchro OK. 99 autres jeux migrés à la main (--clear de l'ancien lanceur puis drive_c → pfx/, nombres de fichiers identiques) ; Tempest effacé par erreur pendant la migration, récupéré par --sync (128 fichiers).
- wsquashfs-manager : TASK-003 de son dépôt (couche pfx/ ou game/).

---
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
