# Work Log

Top-level trace of completed work and key decisions. One entry per task moved to Done — newest at top. Keep entries short (3–5 lines); detailed steps stay in each task's `### Plan` in `DONE.md`.

**Entry template** (insert after this header, before existing entries):

```markdown
## TASK-### — YYYY-MM-DD
**What:** One-line summary of what was delivered.
**Decisions:** Key choices made and why (skip if none).
**Outcome:** Result or follow-ups (skip if obvious from What).

---

## TASK-054 — 2027-01-02
**What:** Une session Moonshine n'est plus prise pour gamescope : `PROTON_DEFAULT=proton-cachyos` y est respecté.
**Decisions:** Le nom de l'affichage fait foi (`gamescope-N`, contre `wayland-N` pour Moonshine) ; Steam Deck inchangé.
**Outcome:** Star Wars Galactic Racer : écran noir sous proton-cachyos, réglé par une surcharge du jeu (GE-Proton).

---

## TASK-061 — 2027-01-01
**What:** Fin de partie signalée au manager aussi quand le lanceur est arrêté par un signal ou tué.
**Decisions:** Lanceur tué : l'agent le voit par inotify sur le verrou du jeu, sans minuterie ; pas de `code`, donc pas compté comme plantage.
**Outcome:** À vérifier sur SteamBox en fermant une session Moonlight en jeu.

---

## TASK-060 — 2026-12-29
**What:** Cache de shaders NVIDIA rangé par jeu : la limite peut enfin retirer les jeux anciens. `--clean` donne sa taille.
**Decisions:** 50 Gio et 30 jours au lieu de 20 et 14 (éviter de recalculer pour rien) ; ancien dossier commun supprimé à la main, sans code de reprise.
**Outcome:** Chaque jeu recalcule ses shaders une fois. À vérifier avec un vrai jeu NVIDIA.

---

## TASK-059 — 2026-12-29
**What:** Fenêtre Settings : les boutons du bas ne sont plus rognés, et la fenêtre s'élargit avec une police agrandie.
**Decisions:** Marges portées par la barre, côté par côté ; test qui mesure la vraie fenêtre, sauté sans `qml6`.

---

## TASK-053 — 2026-12-29
**What:** La synchro ne dit plus « Réseau local uniquement » : titre et message « injoignable » selon la machine (manager ou réseau local).

---

## TASK-056 — 2026-12-29
**What:** `--clean <jeu>` ne traite que ce jeu ; `--clean`, `--clear` et `--erase` refusent un nom vide, invalide ou inconnu, avec un code d'erreur.
**Decisions:** Une seule résolution du jeu nommé pour les trois commandes (`gameArg`) ; jeu monté ou en cours : refus, sans rien démonter.
**Outcome:** `--clear ""` et `--erase ""` visaient le dossier de toutes les sauvegardes : corrigé et testé.

---

## TASK-058 — 2026-12-28
**What:** « Settings… » dans l'icône : une fenêtre pour le Proton par défaut, les composants, les dossiers roms et l'ouverture de session.
**Decisions:** Fenêtre QML par `qml6`, déjà installé avec Plasma (ni kdialog ni zenity ne convenaient) ; `--setup` inchangé, il fait le travail en dessous.
**Outcome:** Vérifié de bout en bout dans SteamBox sur un bus privé. Restent les essais à la souris sur aibox et sur le Deck. Pas encore publié.

---

## TASK-057 — 2026-12-28
**What:** Proton par défaut réglable par machine (`PROTON_DEFAULT`), depuis l'icône ou le manager.
**Decisions:** Clé à part de `PROTON=`, qui s'impose aux jeux ; une famille, pas une version figée ; sans la clé, rien ne change.
**Outcome:** Tests Go, 187 scénarios et suite du manager OK. Pas encore publié.

---

## TASK-055 — 2026-12-27
**What:** GE-Proton par défaut partout (bureau et gamescope), y compris pour les prefixes marqués `CachyOS-…` ; `--setup` l'installe en premier.
**Decisions:** Changer de Proton recalcule les shaders ; vibration en mode XInput perdue au bureau, `PROTON=proton-cachyos` par jeu si besoin.
**Outcome:** Tests Go et 184 scénarios OK ; vérifié avec les Proton de SteamBox et un faux umu. Pas encore publié.

---

## TASK-052 — 2026-12-22
**What:** La synchro à la sortie de veille est lancée par l'agent ; `--sync wake on` et son mot de passe disparaissent.
**Decisions:** L'agent tourne déjà en Big Picture (systemd, `--agent on`) : il attend le signal public de logind, sans second service ni case à cocher.
**Outcome:** Aucun réveil du processus en 20 s sur aibox. Reste l'essai réel sur le Deck.

---

## TASK-041 — 2026-12-22
**What:** Premier lancement d'un jeu sur une machine : la sauvegarde du manager est récupérée dès que le préfixe est créé.
**Decisions:** Fait par le lanceur (agent facultatif, copie directe couverte) ; manager injoignable : le jeu part quand même ; Proton : posée juste avant le jeu.
**Outcome:** Scénarios réels Wine, umu et overlay noyau conformes (174 + 10).

---

## TASK-051 — 2026-12-22
**What:** `--sync wake on` : synchro avec le manager à chaque sortie de veille ; l'agent s'annonce (`online`) à son démarrage. Agent 23.
**Decisions:** Unité système oneshot (l'instance utilisateur de systemd ne voit pas la veille), rien de résident.
**Outcome:** Reste l'essai réel sur le Deck.

---

## TASK-050 — 2026-12-22
**What:** L'agent redémarre après une mise à jour demandée depuis le manager (il s'arrêtait depuis le 12/12).
**Outcome:** Machines déjà arrêtées : relancer l'agent une fois à la main, la mise à jour suivante apporte la correction.

---

## TASK-049 — 2026-12-22
**What:** Adresse publique du manager (agent 22) : essayée quand l'adresse privée ne mène pas à lui.
**Decisions:** Choix fait à la connexion, certificat vérifié avant toute requête. Rien en tâche de fond sur le Deck.
**Outcome:** Réglage côté manager : TASK-045 de wsquashfs-manager.

---

## TASK-048 — 2026-12-22
**What:** agent.log daté, avec la raison des refus, mis de côté en `.old` au-delà de 5 Mio (icône comprise).
**Decisions:** L'agent vide son propre journal en marche (recopie puis troncature) : une rotation au seul lancement ne servirait presque jamais.
**Outcome:** Corrige aussi le délai des transferts, resté à 60 s à la réception quand la trace est active.

---

## TASK-047 — 2026-12-22
**What:** agent.json et sync.json écrits sous verrou : l'agent, l'icône et la ligne de commande ne s'effacent plus leurs changements.

---

## TASK-046 — 2026-12-22
**What:** Réception d'une sauvegarde : la partie locale est remise en place si le remplacement échoue.
**Outcome:** Non publié ; publication (push sur main) après accord.

---

## TASK-045 — 2026-12-21
**What:** Écran noir sous gamescope : Proton-CachyOS remplacé par UMU-Proton (sinon GE-Proton) quand le jeu tourne sous gamescope.
**Decisions:** Pas de `ENABLE_GAMESCOPE_WSI=0` (couleurs délavées en HDR) ; UMU-Proton avant GE-Proton pour garder la DualSense en XInput ; bureau et SteamBox inchangés.
**Outcome:** Validé sur le Deck OLED (Silent Hill en HDR10).

---

## TASK-041 (manager) — 2026-12-21
**What:** Réglages du dossier cachés : `.defaults.autorun`, `.optiscaler.ini` (ancien nom `_` lu s'il est seul).

---

## TASK-044 — 2026-12-21
**What:** `decideSync` applique « la plus lourde gagne » (mesure sans journaux ni caches), liste de l'agent avec game_size/game_newest/game_content (agent 21), pas d'envoi à la sortie d'un jeu sans partie.
**Decisions:** Taille inconnue → conflit ; mêmes cas que le manager (`sync-decisions.yaml`, `save-noise.yaml`).
**Outcome:** Non commité ; publication (push sur main) après accord.

---
```

## TASK-042 — 2026-12-20
**What:** umu-run de `--setup` trouvé hors du PATH : le Deck lance sous Proton au lieu de wine-tkg.
**Decisions:** chemin d'installation de `--setup` cherché après le PATH ; avertissement distinct si umu est là sans Proton.
**Outcome:** Layton marche sous Proton sur le Deck (le bootstrapper EOS ne tue plus le jeu) ; `--clear` du jeu sur le Deck après publication.

---

## TASK-038 — 2026-12-20
**What:** Agent 20 : raccourcis Steam des jeux installés, avec images et collection « WSquash ».
**Decisions:** Écriture Steam fermé seulement ; collection rangée comme Steam (nom au compte, jeux dans localconfig.vdf).
**Outcome:** Essai réel validé par l'utilisateur.

---

## TASK-039 — 2026-12-19
**What:** Mise à jour des « Tools » : version d'avant et nouvelle par outil, « déjà à jour », ou « GitHub ne répond pas ».
**Decisions:** Versions lues là où `--setup` installe ; GitHub muet : jamais dit « à jour », même si la version installée est celle de repli.
**Outcome:** Publié avec l'agent 20.

---

## TASK-037 — 2026-12-19
**What:** Agent 19 : `GET /v1/games/list` donne la version (`GAME_VERSION`) des jeux installés.
**Decisions:** Lecture en arrière-plan, une image à la fois ; champ absent tant qu'elle n'est pas lue.
**Outcome:** Poussé sur main ; scénarios shell et release par la CI (pas de FUSE en local).

---

## TASK-014 — 2026-12-18
**What:** CI complète (scénarios shell compris) exigée avant chaque release ; binaire retiré du dépôt.
**Outcome:** Release 2026.12.18-20-8d2ad3c. Deck à vérifier : s'il a un lanceur d'avant les releases, install.sh.

---

## TASK-032 — 2026-12-18
**What:** `--trial` n'est plus refusé quand l'icône tourne ; vérifié dans SteamBox.

---

## TASK-036 — 2026-12-18
**What:** `--stop` et « Quitter » reconnaissent un jeu lancé par `ws`.

---

## TASK-035 — 2026-12-18
**What:** Envoi et réception des sauvegardes coupés après 30 s sans aucune donnée.
**Decisions:** Délai d'inactivité, pas de durée totale ; posé dans `Client.raw`, donc valable pour toutes les requêtes.

---

## TASK-034 — 2026-12-18
**What:** Le renommage emporte aussi les sauvegardes du mode copy et le chemin d'image mémorisé.
**Decisions:** Un point de montage vide sous la nouvelle clé n'est pas une collision.

---

## TASK-033 — 2026-12-18
**What:** Scénarios shell réparés après la règle de nommage ; deux régressions du lanceur corrigées (`--sync` par nom affiché, `--save`/`--clear`/`--erase` avec un homonyme).
**Decisions:** Clés écrites en dur dans le harnais ; résolution des homonymes limitée aux commandes, `NameKey` (verrous, agent) inchangé.
**Outcome:** 171 + 9 conformes dans SteamBox, protections vérifiées par mutation. Scénarios passés à `roms/win`, comme les machines réelles, et ajoutés à la CI.

---

## TASK-030 — 2026-12-12
**What:** Deck en mode Bureau : petite fenêtre causée par le pilote Wayland de Wine (dalle tournée, Unity en 800×800).
**Decisions:** WAYLAND=0 pour la Steam Deck seulement (profil Portable du manager, 9c65ade) ; lanceur inchangé.
**Outcome:** Plein écran vérifié sur le Deck ; defaults.autorun du Deck mis à jour.

---

## TASK-029 — 2026-12-12
**What:** Agent du Deck joignable en Big Picture : service systemd utilisateur facultatif (`--agent on|off`).
**Decisions:** Service installé ⇒ l'icône passe par systemctl ; sans systemd utilisateur, refus et rien ne change.
**Outcome:** Publié (96ada1f) ; Deck joint depuis le manager en Big Picture après redémarrage.

---

## TASK-031 — 2026-12-12
**What:** Retrait du passage ancien nom → clé (migrateTo, oldNames, KeyOf, Env.ImageSystem) ; gameLockKey fusionné dans gameKey.
**Decisions:** Règle de nommage gardée (TechName, identité, numéro Steam, NameKey) ; contrat : un nom de jeu est la clé ou un nom d'affichage.
**Outcome:** Branche chore/retrait-migration, non publiée (publication groupée avec TASK-014).

---

## TASK-028 — 2026-12-12
**What:** Règle de nommage côté lanceur : contexte d'un jeu au nom technique (`TechName`, contrat names.yaml), identité `saves/.games/<clé>.json`, numéro Steam lu dans l'image, migration seule des anciens dossiers, surcharge `.autorun` par voisin de même clé, agent 17 (name/label/appid).
**Decisions:** Une clé déjà en place n'est jamais renommée ; un dossier listé à l'ancien nom reste servi tel quel jusqu'à sa migration ; préfixe de système seulement sous `roms/<système>/`.
**Outcome:** Non publié : `make build` + push à faire avec accord.

---

## TASK-027 — 2026-12-12
**What:** Agent 16 : `DELETE /v1/saves/tar?discard=1`, suppression sans copie de secours et retrait des archives d'effacement du jeu (`dropped`).
**Decisions:** Archives retrouvées par nom exact (backupNameRe) ; utilisé par l'archivage du manager.
**Outcome:** Non publié : `make build` + push à faire avec accord.

---

## TASK-026 — 2026-12-11
**What:** Icône : « Ouvrir le manager » passe par le portail du bureau (D-Bus), `xdg-open` en secours, échec en notification.
**Decisions:** Aucune variable propre à un bureau dans le code ; le portail ne dépend pas de l'environnement de l'icône.
**Outcome:** Vérifié sur aibox sans `KDE_SESSION_VERSION`. Limite : `xdg-open` peut rendre le code 0 sans avoir rien ouvert.

---

## TASK-025 — 2026-12-11
**What:** Icône : « Derniers jeux », les 15 derniers lancés sur la machine, au lieu de tous les jeux connus ; un clic lance le jeu, « Copier les sauvegardes » retiré (synchro par le manager).

---

## TASK-024 — 2026-12-11
**What:** `--setup fsr4` (DLL de FSR4 pour Wine), messages corrigés ; icône : « Tools » met aussi OptiScaler à jour.
**Decisions:** Proton télécharge sa propre DLL : rien à copier pour lui, `FSR4=1` lui est transmis. Même source et même cache que Proton.

---

## TASK-023 — 2026-12-10
**What:** L'agent (version 15) liste les jeux de tous les systèmes du dossier roms déclaré, plus seulement ceux du dossier d'installation.
**Decisions:** Un seul niveau de sous-dossiers, relu sur événement ; le manager compare par système et nom.

---

## TASK-022 — 2026-12-10
**What:** Cache de shaders NVIDIA limité à 20 Gio, à la fin d'une partie et à `--clean`.
**Decisions:** Rien n'est retiré de ce qui a servi dans les 14 derniers jours.

---

## TASK-021 — 2026-12-10
**What:** L'agent n'installe que dans les dossiers roms déclarés (`--setup roms`), et la recherche du dossier ne bloque plus ses réponses.
**Decisions:** HOME refusé ; événements au lieu d'une minuterie ; pas de recherche après une désinstallation (le dossier changerait au milieu d'un lot).
**Outcome:** Dossier roms du Deck à vérifier.

---

## TASK-020 — 2026-12-10
**What:** L'icône n'envoie plus rien sur D-Bus au repos et revient seule après la perte du bus.
**Decisions:** Relance par exec plutôt que reconnexion (systray ne sait pas se reconnecter).
**Outcome:** 357 LayoutUpdated en 35 s avant, 0 après (aibox) ; gel du bureau reproduit avec dbus-broker et un client figé.

---

## TASK-019 — 2026-12-10
**What:** NTSYNC actif dans SteamBox (module de l'hôte Unraid, device du conteneur).
**Outcome:** /dev/ntsync ouvert par wine-tkg, proton-cachyos et GE-Proton.

---

## TASK-015 à TASK-018 — 2026-12-10
**What:** Écarts avec Steam et Batocera : dossiers du profil dans le prefix, numéro Steam donné à Proton, guillemets de ENV=, clés FPS_LIMIT, DXVK_HUD, GXVK et WAYLAND (lanceur et manager).
**Decisions:** Aucun code de migration : 3 sauvegardes du HOME copiées à la main (Blazing Angels, NFS Most Wanted, Panzer Dragoon). GAMEID numérique seulement si le Proton a un correctif : protonfixes ignore la forme umu-<id>.
**Outcome:** Vérifié avec wine-tkg et proton-cachyos ; rendu GXVK non essayé (aucun jeu Glide). Reste : WINEUSERNAME est ignoré par wine-tkg.

---

## TASK-008 à TASK-013 — 2026-12-10
**What:** Suites de l'audit : fin de partie (jeu à nom relatif), --clear interrompu, --clean sur disque non monté, prefix lu sans unsquashfs, --setup sans GitHub, verrou et commandes de l'agent.
**Decisions:** Dans le doute, un programme Wine compte comme le jeu et un jeu sans image est gardé ; CMD/PRE/ATTACH refusés à distance.
**Outcome:** Tests Go et run-tests.sh (SteamBox, 171 + 9) OK ; fin de partie vérifiée avec le vrai Wine. Publication : TASK-014.

---

## TASK-007 — 2026-12-08
**What:** Sauvegardes du profil Public synchronisées ; dossiers .pc listés par l'agent (agent 14).
**Decisions:** Public garde son nom dans les archives (jamais le profil neutre) ; les agents < 14 refusent ces archives, d'où la mise à jour de tous les clients.

---

## TASK-006 — 2026-12-08
**What:** Tray : sous-menu « Mettre à jour » avec « Proton et umu » (--setup umu, puis CachyOS et GE s'ils sont installés).
**Decisions:** Rien n'est installé d'office ; refusé pendant une partie (le ménage des anciennes versions pourrait retirer le Proton en usage).

---

## TASK-005 — 2026-12-08
**What:** `--update` relance l'agent en marche sur le nouveau binaire.
**Decisions:** Pas de relance quand l'appelant est l'agent (POST /v1/update se relance déjà par exec).
**Outcome:** Constaté sur la SteamBox : agent resté sur l'ancien fichier supprimé après un `--update` en terminal.

---

## TASK-004 — 2026-12-08
**What:** GET /v1/config renvoie `hardware` (GPU avec ID PCI et intégrée/dédiée, modèle DMI, fsync, dxvk-nvapi/Reflex) ; agent 13.
**Decisions:** tout lu dans /sys, aucune lecture ne fait échouer la réponse ; `gpu` gardé pour les managers anciens ; détection dxvk-nvapi recopiée de prefix.go (package main non importable).
**Outcome:** sert les profils d'usage de la page Configuration du manager.

---

## TASK-003 — 2026-12-06
**What:** Prefix Wine séparé du dossier du jeu, sur le modèle de Steam : `saves/<jeu>/pfx` (prefix) et `saves/<jeu>/game` (couche d'un jeu seul) ; S:\ ne voit plus que le jeu.
**Decisions:** Aucun code de compatibilité ; migration faite une fois à la main (--clear de l'ancien lanceur, puis drive_c → pfx/).
**Outcome:** Tests unitaires et run-tests.sh (SteamBox, 171 + 9) OK ; Tempest Rising validé avec OptiScaler. Manager adapté (sa TASK-003).

---

## TASK-002 — 2026-12-06
**What:** Plantage d'OptiScaler (e06d7363) sur Tempest Rising expliqué : sa recherche de nvngx_dlssd.dll parcourait la racine du jeu, qui était celle du prefix (`pfx -> .`, `z: -> /`).
**Outcome:** Corrigé par TASK-003, OPTISCALER=1 remis ; bug amont (liens suivis, exception dans DllMain) à signaler à OptiScaler.

---

## TASK-001 — 2026-12-06
**What:** Fin de partie : restes de Wine (umu.exe, services) arrêtés 30 s après la sortie du jeu (`EXIT_GRACE`), `--stop` et « Quitter : <jeu> » dans le tray.
**Decisions:** Pas de règle CPU ni de délai sur le jeu lui-même : on n'agit qu'une fois tous les .exe hors `C:\windows` terminés ; `--stop` plutôt que `--umount` pour garder la fin normale (synchro des sauvegardes).
**Outcome:** Validé sur Tempest Rising : tray (arrêt et démontage en 2 s) et arrêt automatique réel (umu.exe bloqué par sa fenêtre de rapport de bug, arrêté 30 s après la fin du jeu). Suite possible : option B (jeu figé sans fenêtre).

---
