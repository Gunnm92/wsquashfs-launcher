# WSquashFS Launcher

Launcher standalone pour fichiers `.wsquashfs` de Batocera sur n'importe quel Linux — machine physique ou conteneur Docker.

Compatible avec Pegasus Frontend, EmulationStation et autres launchers.

## Description

Ce projet permet de monter et exécuter des fichiers `.wsquashfs` (format Batocera pour les jeux Windows) sur n'importe quelle distribution Linux, avec ou sans FUSE disponible.

Le script détecte automatiquement les capacités de l'environnement et choisit le mode de montage optimal :

| Mode | Conditions | Sauvegardes |
|---|---|---|
| **overlay** | overlay du noyau dans un namespace utilisateur si l'environnement le permet, sinon fuse-overlayfs ; image montée par le lanceur lui-même | Isolées dans `SAVES_DIR/<clé>` (prefix et couche du jeu) |
| **copy** | image montée par le lanceur, ou unsquashfs sans FUSE | Prefix dans `SAVES_DIR/<clé>/pfx` ; dans la copie de travail si l'image contient le prefix |

`<clé>` est le nom technique du jeu (minuscules et chiffres, sans accents ni ponctuation ni `(...)`/`[...]`, système préfixé hors Windows) : retoucher le nom de l'image ne change pas son dossier.

Le prefix Wine n'est jamais dans le dossier du jeu, comme sous Steam : une
image (ou un dossier) qui ne contient que le jeu a son prefix à part, dans
`SAVES_DIR/<clé>/pfx`, et le jeu est monté seul (le lecteur S:\ de Proton ne
voit que lui). Une image qui contient un prefix (format Batocera, jeu sous
`drive_c`) reste un prefix : sa couche haute est `SAVES_DIR/<clé>/pfx`.

En mode **copy**, le résultat de l'extraction est mis en cache — les relances suivantes sont instantanées tant que le fichier `.wsquashfs` n'a pas changé.

## Fonctionnalités

- Détection automatique Docker / machine physique
- Sélection automatique du mode de montage (overlay → copy)
- Fallback `unsquashfs` si FUSE est bloqué (conteneurs sans `CAP_SYS_ADMIN`)
- Cache d'extraction persistant (relance rapide)
- Support complet du format `autorun.cmd` de Batocera
- Configuration Wine automatique (DXVK, VKD3D, ESYNC, FSYNC, LANG, ENV)
- Support versions Wine multiples, Proton, runner personnalisé
- Import automatique des fichiers `.reg`
- Nettoyage automatique des montages (trap EXIT/INT/TERM)
- Aucun `eval` : les commandes sont passées en listes d'arguments (sans shell),
  sauf `PRE=` et `ATTACH=` de l'autorun.cmd, qui sont des lignes de commande

## Installation

### Installation rapide (curl)

```bash
# Sans sudo (recommandé)
curl -fsSL https://github.com/Gunnm92/wsquashfs-launcher/releases/latest/download/wsquashfs-launcher \
  -o ~/.local/bin/wsquashfs-launcher && chmod +x ~/.local/bin/wsquashfs-launcher
```

```bash
# Avec sudo (système)
curl -fsSL https://github.com/Gunnm92/wsquashfs-launcher/releases/latest/download/wsquashfs-launcher \
  | sudo tee /usr/local/bin/wsquashfs-launcher > /dev/null \
  && sudo chmod +x /usr/local/bin/wsquashfs-launcher
```

```bash
# Première installation : install.sh télécharge le lanceur (empreinte SHA-256
# vérifiée) s'il est absent, puis lui passe la main (wsquashfs-launcher --setup)
curl -fsSL https://raw.githubusercontent.com/Gunnm92/wsquashfs-launcher/main/install.sh | bash
```

Tout le reste est fait par le lanceur lui-même : `wsquashfs-launcher --setup`
installe le binaire qui tourne (aucun second téléchargement), vérifie les
dépendances, configure le PATH et associe les `.wsquashfs` ; `--update` le met
à jour ensuite. `--setup` détecte la distribution et installe les paquets système :

- **Debian/Ubuntu** (apt) : `wine32:i386`, `libxkbcommon0:i386`, `fuse3`,
  `squashfs-tools`, `xz-utils`, `fuse-overlayfs`, `attr`, `zstd`, `unzip` et,
  si disponibles, `mangohud` / `mangohud:i386` (facultatifs) ;
- **Arch, CachyOS, Manjaro, EndeavourOS** (pacman) : les mêmes outils, les
  bibliothèques 32 bits de wine-tkg (dépôt `[multilib]`, à activer s'il ne
  l'est pas) avec la version 32 bits des pilotes Vulkan installés (NVIDIA,
  AMD, Intel), et `mangohud` / `lib32-mangohud`. Seuls les paquets manquants
  sont installés ; un paquet absent des dépôts est signalé et ignoré.

Puis il propose, quelle que soit la distribution :

- **wine-tkg / wine-ge** (jeux arcade Batocera) dans `~/.local/share/wsquashfs/wine`
- **umu-run** (paquet `umu-launcher` sous Arch/CachyOS, sinon zipapp avec un
  lien dans le dossier d'installation) et un **Proton** : **GE-Proton**
  (dernière release GitHub), sinon **proton-cachyos** (variante « slr », archive
  x86-64-v3 si le processeur le permet) ou **UMU-Proton** (Proton de Valve), empreintes
  SHA-512 vérifiées, dans `~/.local/share/Steam/compatibilitytools.d` — dans
  le dossier de l'utilisateur et sur toutes les distributions, pas par le
  gestionnaire de paquets : rien n'est perdu à la mise à jour d'une image
  Docker. GE-Proton est proposé même si un autre Proton est déjà là. Ces
  Proton sont nécessaires aux jeux PC récents (images sans prefix, prefixes
  créés par Proton), inutiles pour l'arcade seule ;
- **DXVK, VKD3D-Proton et d7vk** (dernières versions GitHub) dans
  `~/.local/share/wsquashfs/{dxvk,vkd3d-proton,d7vk}` : rendu Vulkan des jeux
  lancés par Wine ;
- **OptiScaler** (facultatif, ~300 Mo, dernière release GitHub, empreinte
  SHA-256 vérifiée, archive .7z : paquet `7zip`) dans
  `~/.local/share/wsquashfs/optiscaler` : upscaler (DLSS, FSR, XeSS) et
  génération d'images ajoutés aux jeux, activés jeu par jeu (`OPTISCALER`) ;
- **GXVK** (seulement par `--setup gxvk`, ~8 Mo) dans
  `~/.local/share/wsquashfs/gxvk` : jeux 3dfx Glide, activés jeu par jeu (`GXVK=1`).

Il termine par `wsquashfs-launcher --doctor`. Options, sans tirets : `dry-run` (montre ce
qui serait fait sans rien modifier), `yes` (sans questions), `uninstall`,
`ge-proton` (installe seulement la dernière version de **GE-Proton**, le Proton
par défaut, SHA-512 vérifiée, dans `~/.local/share/Steam/compatibilitytools.d` ; à
relancer pour passer à une version plus récente, les précédentes sont retirées),
`proton-cachyos` (installe seulement la dernière version de **proton-cachyos**,
même dossier ; à relancer pour la mettre à jour, les précédentes sont retirées),
`umu` (installe ou met à jour seulement **umu-run** : dernière version de la
zipapp GitHub, ou paquet pacman sur Arch, mis à jour par `pacman -Syu` ; et
**UMU-Proton**, dont les précédentes versions sont retirées),
`optiscaler` (installe ou met à jour seulement **OptiScaler**),
`gxvk` (installe ou met à jour seulement **GXVK**),
`roms DOSSIER...` (seul sur la ligne : déclare les dossiers où l'agent installe des
jeux, à la place des précédents, sans rien installer ni redémarrer). proton-cachyos
n'est installé que si GE-Proton n'a pas pu l'être, ou à la demande, pour les jeux
qui le veulent (`PROTON=proton-cachyos`).
Les questions sont posées au terminal, y compris avec `curl … | bash`.

### Prérequis

```bash
# Debian/Ubuntu — machine physique (overlay complet)
sudo apt install fuse3 fuse-overlayfs wine

# Debian/Ubuntu — Docker sans FUSE (fallback unsquashfs)
sudo apt install squashfs-tools wine

# Arch Linux
sudo pacman -S fuse3 fuse-overlayfs wine
# jeux PC récents (images sans prefix, prefixes Proton) : umu + un Proton
sudo pacman -S umu-launcher        # Proton : wsquashfs-launcher --setup ge-proton
# wine-tkg (Kron4ek, non WoW64) : jeux 32 bits
sudo pacman -S lib32-libxkbcommon
# MangoHud (facultatif : mangohud wsquashfs-launcher jeu.wsquashfs)
sudo pacman -S mangohud lib32-mangohud
```

### Installation manuelle du lanceur

Le binaire et son empreinte SHA-256 sont dans la
[dernière release](https://github.com/Gunnm92/wsquashfs-launcher/releases/latest).
Pour le compiler (Go requis, voir « Lanceur (Go) » dans CONTRIBUTING.md) :

```bash
git clone https://github.com/Gunnm92/wsquashfs-launcher.git
cd wsquashfs-launcher
make build
sudo cp wsquashfs-launcher /usr/local/bin/
# ou sans sudo
cp wsquashfs-launcher ~/.local/bin/
```

#### Avec Make

```bash
make install      # ./wsquashfs-launcher --setup : ~/.local/bin (/usr/local/bin en root)
make uninstall
```

### Vérifier l'installation

```bash
wsquashfs-launcher --help
./test-setup.sh
```

## Utilisation

Aucun privilège requis : l'image est montée en utilisateur (overlay du
noyau dans un namespace utilisateur, ou fuse-overlayfs), y compris les paquets
Batocera dont les fichiers appartiennent à root. Les sauvegardes et le
prefix appartiennent à l'utilisateur qui lance le jeu. `sudo` reste pris en
charge (ancien usage de certains frontends), mais n'apporte rien.

```bash
# Lancer un jeu (commande de l'autorun.cmd)
wsquashfs-launcher /path/to/game.wsquashfs

# Lancer un autre programme dans le prefix du jeu : exécutable du jeu
# (chemin relatif au prefix ou au DIR de l'autorun.cmd, casse ignorée)
# ou outil Wine (winecfg, regedit, cmd, explorer, control joy.cpl...)
wsquashfs-launcher --exec game.wsquashfs Config.exe
wsquashfs-launcher --exec game.wsquashfs drive_c/dossier/Lanceur.exe
wsquashfs-launcher --exec game.wsquashfs winecfg

# Forcer un runner Wine/Proton (nom ou partie du nom d'un runner installé
# dans /opt, /usr/wine, ~/.local/share/wsquashfs/wine ou un dossier Proton
# de Heroic/Steam, chemin d'un binaire wine, ou "system") — combinable
# avec --exec. Un Proton sur un jeu à prefix Proton ou sans prefix est lancé
# via umu, comme PROTON= dans l'autorun.cmd ; sur un prefix Wine (Batocera),
# son Wine est lancé directement.
wsquashfs-launcher --wine GE-Proton9 game.wsquashfs

# Outils extérieurs (MangoHud, gamemode...) : placés devant la commande,
# leurs variables d'environnement sont transmises au jeu (32 bits :
# lib32-mangohud)
mangohud wsquashfs-launcher game.wsquashfs

# Monter le jeu et le laisser monté pour le modifier à la main (les
# modifications vont dans le dossier de sauvegardes, jamais dans le paquet)
wsquashfs-launcher --mount game.wsquashfs
wsquashfs-launcher --umount game.wsquashfs     # ou --umount seul : tous les jeux

# Quitter le jeu en cours quand il est figé, ou quand Wine ne se ferme pas
# après lui : Wine est arrêté, puis la partie finit normalement (démontage,
# synchro des sauvegardes). Sans jeu : le seul en cours. Aussi dans le tray.
wsquashfs-launcher --stop [game.wsquashfs]

# Installer un jeu (l'inverse de --pack) : extrait l'image dans un dossier,
# pour jouer sans FUSE. Défaut : à côté de l'image (MonJeu.wsquashfs →
# MonJeu/). L'image est conservée ; ses sauvegardes ne sont pas reprises ;
# un dossier existant n'est jamais écrasé.
wsquashfs-launcher --install MonJeu.wsquashfs [dossier]
# Lancer le jeu installé, sur place (même choix de Wine/Proton, sans
# montage : le jeu écrit directement dans son dossier) — hors
# EmulationStation, qui n'affiche que les .wsquashfs. Même chose pour un
# prefix .wine.
wsquashfs-launcher /chemin/MonJeu

# Essayer un jeu avant de l'empaqueter : un dossier .pc est monté en overlay
# comme le serait son image (fuse-overlayfs, sinon overlay noyau). Le dossier n'est jamais
# modifié ; prefix et fichiers modifiés vont dans saves/MonJeu (pfx/ et
# game/), repris ensuite par MonJeu.wsquashfs.
wsquashfs-launcher /chemin/MonJeu.pc

# Version du jeu (GAME_VERSION= de l'autorun.cmd), type de prefix, commande
# et taille — lus dans l'image sans la monter (aussi sur un dossier installé)
wsquashfs-launcher --info MonJeu.wsquashfs

# Réglages finaux du jeu et couche d'où vient chacun (voir « Réglages par
# couches »), ENV= variable par variable, emplacement des sauvegardes
wsquashfs-launcher --show MonJeu.wsquashfs [--set NVAPI=0]

# Réglage pour ce lancement seulement (répétable), plus fort que tout fichier
wsquashfs-launcher --set NVAPI=0 --set ENV=DXVK_HUD=fps MonJeu.wsquashfs

# Préparer le prefix (création/mise à jour, DXVK, VKD3D, NVAPI, registre)
# sans lancer le jeu
wsquashfs-launcher --prepare MonJeu.wsquashfs

# Essai sans écran : le jeu tourne dans gamescope en arrière-plan
wsquashfs-launcher --headless MonJeu.wsquashfs

# Essai automatique : lance le jeu pendant la durée (60 s par défaut), observe
# ses processus et fenêtres, l'arrête et écrit le rapport en JSON
wsquashfs-launcher --trial MonJeu.wsquashfs [durée] [session NOM] [screenshot FICHIER]

# Créer un .wsquashfs (zstd) à partir d'un prefix Wine ou d'un jeu seul
wsquashfs-launcher --pack MonJeu.wine          # → MonJeu.wsquashfs
wsquashfs-launcher --pack MonJeu.pc            # → MonJeu.wsquashfs
# Image existante : confirmation au terminal (et proposition de réinitialiser
# ses sauvegardes), refus sans terminal. L'ancienne image n'est remplacée
# qu'une fois la nouvelle construite.

# Ménage sans risque : supprime les copies de travail et les doublons des
# sauvegardes (fichiers du jeu recopiés sans modification, DLL que Proton
# recopie à chaque lancement). Tout ce que le jeu a écrit est gardé ; jeux en
# cours exceptés. Ne garde que les 3 dernières archives de --erase par jeu.
# Retire aussi les jeux sans image (renommée ou retirée) qui n'ont plus rien
# d'écrit : overlay vide (dossiers et marqueurs seulement) et chemin mémorisé.
# Gardés : un jeu qui a des fichiers dans game/ (scores), et un jeu dont le dossier
# de l'image est absent ou vide (disque ou partage sans doute non monté).
# Retire enfin les anciennes versions de GE-Proton, UMU-Proton et proton-cachyos installées par
# --setup (~/.local/share/Steam/compatibilitytools.d) : la plus récente de
# chaque famille est gardée, ainsi qu'un Proton en cours d'utilisation ; un
# prefix créé par une version retirée passe à la plus récente de sa famille.
# Proton du système, de Steam ou de Heroic : jamais touchés.
# Cache de shaders NVIDIA (un dossier par jeu) au-delà de 50 Gio : les jeux les plus anciens en
# sortent, jamais ceux des 30 derniers jours (fait aussi à la fin d'une partie) ; ce cache se
# reconstruit au lancement, au prix de saccades. Le bilan donne sa taille.
wsquashfs-launcher --clean

# Un seul jeu : sa copie de travail et ses doublons (et ses shaders NVIDIA si son image a
# disparu), rien d'autre (ni archives, ni Proton, ni autres jeux). Jeu désigné par son nom, son image ou son dossier .pc,
# comme pour --clear et --erase. Jeu inconnu, en cours ou monté : rien n'est
# supprimé, code de sortie 1.
wsquashfs-launcher --clean "Nom du jeu"

# Plus profond : ne garder que drive_c/users (sauvegardes de partie) de tous
# les jeux, ou d'un seul. Prefix recréé au lancement suivant ; scores et
# réglages écrits ailleurs (jeux arcade, dossier du jeu, registre) perdus.
# Aucune archive. Interrompu, il reprend sans perte (drive_c/users est remis en
# place au --clear, au --erase ou au lancement suivant).
wsquashfs-launcher --clear ["Nom du jeu"]

# Tout effacer, de tous les jeux ou d'un seul : drive_c/users est archivé dans
# ~/.local/share/wsquashfs/backups (<jeu>-AAAAMMJJ-HHMMSS.tar.zst), puis
# toutes les sauvegardes du jeu sont supprimées ; il repart de son image, et
# --list ne le montre plus.
# Restauration : tar -xf <archive> -C ~/.local/share/wsquashfs/saves/<jeu>/pfx/
wsquashfs-launcher --erase ["Nom du jeu"]

# Copier les sauvegardes de partie d'un jeu dans la ludothèque,
# <racine>/saves/<système>/<jeu>/drive_c/users/... : Documents, Saved Games,
# AppData (caches exclus). Sens unique, rien n'est supprimé ; pour les
# retrouver ailleurs (Batocera, autre machine). Inutile pour un jeu à
# SAVEDIR=/SAVEFILES=. Restauration, jeu arrêté :
#   cp -a <racine>/saves/<système>/<jeu>/drive_c ~/.local/share/wsquashfs/saves/<jeu>/pfx/
wsquashfs-launcher --save "Nom du jeu"

# Même copie pour tous les jeux.
wsquashfs-launcher --saves

# Jeux connus : état (en cours, verrouillé, monté), version, taille des
# sauvegardes et image d'origine (mémorisée au lancement, sinon cherchée dans
# les roms/). Un jeu dont l'image n'existe plus n'est pas listé : une note
# propose --clean s'il n'a plus rien d'écrit, sinon de réinstaller le jeu.
wsquashfs-launcher --list

# Vérifier l'installation : FUSE, Wine/Proton et runners, umu, DXVK, VKD3D,
# d7vk, manettes (hidraw), dossiers. Code 1 si aucun
# jeu ne peut être lancé.
wsquashfs-launcher --doctor

# Afficher l'aide
wsquashfs-launcher --help
```

### Lancer un dossier de jeu sans autorun.cmd

Un dossier de jeu brut (par exemple un jeu GOG copié tel quel, `Jeu/` sans
suffixe `.pc`) se lance comme un dossier `.pc` : monté en overlay, jamais
modifié, prefix et fichiers modifiés dans `saves/Jeu` (`pfx/`, `game/`) et
`saves/.images/Jeu`. Le
lanceur cherche l'exécutable parmi les `.exe` du dossier, en ignorant
désinstalleurs, redistribuables et rapporteurs de plantage.

- un seul exécutable (ou un seul à la racine) : utilisé, rien n'est écrit ;
- plusieurs : le plus proche du nom du dossier est lancé, et `Jeu.autorun` est
  écrit à côté du dossier (`DIR=` et `CMD=`, autres candidats en `REM`). Un
  avertissement le signale : le vérifier ou le modifier, ou renommer le dossier
  en `Jeu.pc` pour l'analyser dans le manager ;
- aucun : arrêt avec la liste des fichiers écartés ; `--set CMD=Jeu.exe` ou
  `--exec programme` permettent de lancer quand même.

```
wsquashfs-launcher /chemin/Jeu
```

### Complétion (Tab)

`--setup` installe une complétion bash (`~/.local/share/wsquashfs/completion.bash`,
chargée par `~/.bashrc` ; nouveau terminal pour en profiter). Tab complète les
commandes (`--sy` → `--sync`), les jeux qui ont des sauvegardes sur cette machine
(`--sync`, `--save`, `--clean`, `--clear`, `--erase` ; avec les dossiers déclarés et les jeux
Switch pour `--sync`), les mots-clés (`status`, `dir`, `forget`, `reset`, `run`,
`json`…), les machines associées (`--sync forget`, `--pair forget`), les dossiers
déclarés (`--sync dir forget`) et les runners (`--wine`). Les noms avec espaces
ou apostrophes sont échappés. Ailleurs (jeu à lancer, `--info`, `--pack`…) : les
noms de fichiers. Seulement ce qui est sur cette machine : un jeu présent
uniquement en face se tape à la main. `--setup uninstall` la retire.

### Variables d'environnement

```bash
export WSQUASHFS_SAVES_DIR="$HOME/mes-sauvegardes"   # sauvegardes overlay
export WSQUASHFS_CACHE="$HOME/.cache/mes-jeux"        # cache de travail
export WSQUASHFS_BACKUP_DIR="$HOME/archives"          # archives de --erase
                               # (défaut : ~/.local/share/wsquashfs/backups)
export WSQUASHFS_OVERLAY=auto  # auto (défaut) : overlay noyau, repli sur
                               # fuse-overlayfs ; fuse : toujours fuse-overlayfs ;
                               # kernel : sans repli
export WSQUASHFS_VIRTUAL_DESKTOP=1920x1080   # bureau virtuel Wine pour tous les
                               # jeux (aussi par jeu : VIRTUAL_DESKTOP=)
export WSQUASHFS_NVAPI=auto    # NVAPI / DLSS. auto (défaut) : actif si carte
                               # NVIDIA et dxvk-nvapi présents ; 0 coupe, 1 demande
                               # (aussi par jeu : NVAPI=)
export WSQUASHFS_VKREFLEX=auto # couche Reflex de dxvk-nvapi. auto (défaut) : active
                               # si NVAPI l'est et la couche installée ; 1 force
                               # NVAPI ; 0 coupe (aussi par jeu : VKREFLEX=)
export WSQUASHFS_FSR=1         # FSR de Wine en plein écran (défaut 0 ; par jeu : FSR=1)
export WSQUASHFS_FSR4=1        # FSR4 (carte AMD) : Proton télécharge sa DLL, Wine
                               # utilise celle de --setup fsr4 ; le jeu décide
                               # (défaut 0 ; par jeu : FSR4=1)
export WSQUASHFS_OPTISCALER=1  # OptiScaler (--setup optiscaler) relié dans le dossier
                               # de l'exe (défaut 0 ; par jeu : OPTISCALER=, voir plus bas)
export WSQUASHFS_DXVK=0        # désactive DXVK (activé par défaut)
export WSQUASHFS_FPS_LIMIT=60  # images par seconde au plus, Direct3D (par jeu : FPS_LIMIT=)
export WSQUASHFS_DXVK_HUD=fps  # affichage DXVK à l'écran (par jeu : DXVK_HUD=)
export WSQUASHFS_WAYLAND=1     # 1 : Wayland, 0 : X11 ; défaut : choix du runner
                               # et de la session (par jeu : WAYLAND=)
export WSQUASHFS_GXVK=1        # Glide par GXVK (--setup gxvk ; défaut 0 ; par jeu : GXVK=1)
export WSQUASHFS_EXIT_GRACE=60 # fin de partie : délai avant d'arrêter les restes
                               # de Wine (défaut 30 s, 0 = jamais ; par jeu : EXIT_GRACE=)
export WSQUASHFS_HIDRAW=1      # manettes Sony par hidraw ("DisableHidraw"=0)
                               # si lisibles ; défaut XInput (Xbox), comme
                               # Batocera — jeux gérant la DualSense seulement.
export WSQUASHFS_D7VK=0        # désactive d7vk (DirectDraw → Vulkan, activé par
                               # défaut si /usr/share/d7vk/x32/ddraw.dll existe)
export WSQUASHFS_BATOCERA_SAVES=/chemin/saves/<système>   # dossier des
                               # sauvegardes SAVEDIR/SAVEFILES (défaut : saves/
                               # à côté de roms/, comme Batocera)

wsquashfs-launcher game.wsquashfs
```

### Intégration Pegasus Frontend

```
collection: Windows Games (WSquashFS)
shortname: wsquashfs
extensions: wsquashfs
launch: wsquashfs-launcher "{file.path}"

game: Mon Jeu
file: MonJeu.wsquashfs
```

### Intégration EmulationStation

```xml
<system>
  <name>wsquashfs</name>
  <fullname>Windows (WSquashFS)</fullname>
  <path>~/roms/wsquashfs</path>
  <extension>.wsquashfs</extension>
  <command>wsquashfs-launcher %ROM%</command>
  <platform>pc</platform>
  <theme>windows</theme>
</system>
```

## Format autorun.cmd

Le fichier `autorun.cmd` à la racine du `.wsquashfs` configure l'exécution. Utilise le format Batocera (paires `CLE=valeur`, fins de ligne DOS tolérées).

### Variables de base

| Variable | Obligatoire | Description |
|---|---|---|
| `CMD` | ✅ | Exécutable et arguments (`jeu.exe -fullscreen` ou `"Mon Jeu.exe" -fullscreen`) |
| `DIR` | — | Chemin vers le dossier de l'exécutable (relatif à la racine du wsquashfs) |
| `GAME_VERSION` | — | Version du jeu packagé (`1.04`, `v2.1.0 GOG`…), affichée au lancement, par `--info`, `--pack` et `--install`. Ignorée par Batocera, qui ne lit que les clés qu'il connaît : l'image reste compatible |
| `PRE` | — | Commande lancée une fois **avant** le jeu, dans son dossier (DIR), avec l'utilisateur et l'environnement du jeu (`WINEPREFIX`…). Un échec arrête le lancement. Sert à préparer des fichiers que l'image ne peut pas contenir tels quels. Ligne de commande comme `CMD` : ses guillemets sont gardés | `sh pre.sh` |
| `ATTACH` | — | Commande lancée **pendant** le jeu, une fois son processus trouvé dans le prefix du jeu (sans délai maximal) ; `GAME_PID` contient son PID. Elle accompagne le jeu jusqu'à la fin de tous ses processus Wine (lanceur intermédiaire compris), a ensuite 5 s pour finir seule, puis est arrêtée avec tout ce qu'elle a lancé | `sh attach.sh` |
| `EXIT_GRACE` | `30` | Fin de partie : une fois tous les programmes du jeu terminés (tout programme Windows hors de `C:\windows`, des services de Wine et des outils de Proton), délai en secondes avant d'arrêter ce qui reste de Wine dans le prefix (`umu.exe`, services, wineserver), puis la chaîne umu/Proton si elle ne rend pas la main. Sans cela, un `umu.exe` qui ne se termine pas laisse le jeu « en cours » et l'image montée indéfiniment. Rien n'est fait tant qu'un programme du jeu tourne, ni avant d'en avoir vu un. `0` : jamais (seul `--stop` arrête) | `60`, `0` |
| `ATTACH_PROCESS` | — | Nom du processus attendu par `ATTACH` (15 caractères au plus, comme le noyau). Défaut : l'exécutable de `CMD` ; à renseigner quand `CMD` est un lanceur qui démarre le vrai jeu | `Jeu.exe` |

`PRE` et `ATTACH` exécutent des commandes Linux sur la machine, hors de Wine :
n'utiliser que des images de confiance. Ni l'une ni l'autre n'est lancée par
`--exec`. Batocera les ignore, comme `GAME_VERSION` : un jeu qui en dépend n'y
fonctionnera pas tel quel.

### Variables Wine

| Variable | Description | Exemples |
|---|---|---|
| `WINE` | Wine joint à l'image (`runners/<VERSION>/`), sinon version dans `/opt/wine-<VERSION>/bin/wine`, ou `system` pour le Wine du système. Introuvable : erreur | `9.0`, `tkg`, `system` |
| `PROTON` | Proton joint à l'image (`runners/<nom>/`), sinon runner Proton de Heroic/Steam (nom du dossier ou version). Nom de famille sans version (`GE-Proton`, `UMU-Proton`, `proton-cachyos`) : la version la plus récente installée, rien de figé (GE-Proton : `--setup ge-proton`). Introuvable : erreur (plus de repli sur un autre Proton) | `GE-Proton`, `MonProton-11.0`, `UMU-Proton-10.0-4` |
| `PROTON_DEFAULT` | Famille de Proton préférée quand le jeu n'impose rien, dans sa version la plus récente installée. Réglage de la **machine** (`~/.config/wsquashfs/defaults.autorun`, « Settings… » de l'icône ou manager), pas de l'image ; `PROTON`, `WINE`, `--wine` et un runner joint l'emportent. Famille absente : avertissement, puis l'ordre habituel (défaut : GE-Proton) | `GE-Proton` / `proton-cachyos` / `UMU-Proton` |
| `RUNNER` | Chemin **absolu** d'un binaire wine de la machine (un runner joint au jeu passe par `runners/` et `PROTON`/`WINE`) | `/opt/wine-custom/bin/wine` |
| `ARCH` | Architecture Wine (défaut : `win64`) | `win32`, `win64` |
| `LANG` | Langue (`LC_ALL`) | `fr_FR.UTF-8` |
| `ENV` | Variables d'environnement additionnelles ; guillemets autour d'une valeur avec espaces | `VAR1=val1 VAR2="val 2"` |
| `OPTISCALER` | Interrupteur, **jamais dans l'`autorun.cmd` de l'image** (figé au `--pack`) : couche machine, dossier (`.defaults.autorun`), surcharge (`<jeu>.wsquashfs.autorun`) ou `--set`. `1` : OptiScaler (installé par `--setup optiscaler`) chargé comme `dxgi.dll` ; un nom (`winmm`, `version`, `dbghelp`, `d3d12`, `wininet`, `winhttp`) pour un jeu qui a déjà son `dxgi.dll` ou plante avec. Au lancement, ses fichiers sont reliés dans le dossier de l'exécutable (couche de sauvegardes) et `<nom>=n,b` ajouté à `WINEDLLOVERRIDES` après `ENV=` ; un fichier du jeu du même nom (son `libxess.dll`, son `amd_fidelityfx_*.dll`) est gardé, jamais remplacé ; fakenvapi seulement sans carte NVIDIA. `OptiScaler.ini` est copié une fois : réglages du menu (touche Inser) propres au jeu. À cette copie, des modèles partiels (`~/.config/wsquashfs/optiscaler.ini` pour la machine, puis `.optiscaler.ini` à côté de l'image pour le dossier) remplacent ou ajoutent leurs clés `Clé=valeur` dans leur `[Section]` ; le dossier l'emporte. Clé retirée : liens retirés au lancement suivant. Défaut `0` | `1`, `winmm` |
| `HIDRAW` | `1` : manettes Sony par hidraw pour ce jeu s'il gère la DualSense **lui-même**, sans Steam Input (repli XInput si illisible) ; défaut XInput. La DualSense elle-même vient de Sunshine : une DualSense USB, avec sa carte son et ses haptiques HD sous SteamBox ([sunshine-ds](https://github.com/Gunnm92/sunshine-ds), [ds5-usbip](https://github.com/Gunnm92/ds5-usbip)) ; le lanceur ne fait que régler le préfixe. Sous GE-Proton, le mode XInput passe aussi par hidraw : GE confie toujours les manettes Sony à hidraw et les convertit en XInput (`PROTON_SONY_HIDRAW_XINPUT=1`, posé par le lanceur) | `1` |

### Runner joint au jeu

Un jeu qui ne fonctionne qu'avec un runner précis (Proton modifié pour lui,
comme `MonProton` ci-dessous, ou un Wine particulier à un jeu arcade) peut le
porter dans son image : l'image reste autonome, rien à installer sur la
machine.

```
MonJeu.wine/                         → wsquashfs-launcher --pack, sans option
├── autorun.cmd    PROTON=MonProton-11.0
├── runners/
│   └── MonProton-11.0/              dossier du runner tel quel
│       (Proton : proton + files/bin/wine ; Wine : bin/wine)
└── drive_c/ …
```

- `PROTON=<nom>` ou `WINE=<nom>` cherchent d'abord `runners/<nom>/` (aussi
  `runners/wine-<nom>/`, casse ignorée), puis les runners de la machine. Sans
  clé, un runner seul dans `runners/` est utilisé.
- Priorité : `--wine` > runner joint > runners de la machine.
- Il sert depuis l'image en lecture seule : Proton n'écrit rien dans les
  sauvegardes, et son chemin ne change pas d'un lancement à l'autre (sinon
  Proton refait la mise en place du prefix).
- Un runner nommé introuvable (ni dans l'image ni sur la machine) arrête le
  lancement avec un message : le jeu ne part plus sous un autre runner qu'il
  ne supporte pas.
- Pour les runners propres à un jeu seulement : un Proton standard (UMU-Proton,
  GE-Proton, proton-cachyos) n'a pas à être joint, le choix automatique de la
  machine reste meilleur. Compter ~250 Mo compressés pour un Proton.
- Batocera ignore `runners/` (seulement de la place). `--info` indique si le
  runner est joint à l'image.

### Choix du runner Wine

Sans `WINE`, `PROTON`, `RUNNER`, runner joint ni `--wine` :

- **Prefix créé par Proton** (Heroic, Steam : fichier `config_info` à la racine) :
  la même version de Proton, cherchée dans `~/.config/heroic/tools/proton`,
  `~/.local/share/Steam/compatibilitytools.d`, `~/.steam/root/compatibilitytools.d`
  et `/usr/share/steam/compatibilitytools.d`. Si elle est absente : la
  famille choisie par `PROTON_DEFAULT`, sinon le GE-Proton le plus récent, sinon la
  même famille que le prefix, proton-cachyos, UMU-Proton, puis n'importe quel Proton
  installé.
  Le jeu est lancé **via umu** (`umu-run` du paquet umu-launcher, à défaut celui
  de Heroic) avec le script `proton`, comme Heroic : Proton gère alors le prefix,
  DXVK, VKD3D et NVAPI. Sans umu, le Wine du Proton est lancé directement (avec
  un avertissement : certains jeux ne s'affichent pas). `WSQUASHFS_UMU=0` pour
  forcer ce mode. Les DLL que Proton copie d'ordinaire dans chaque prefix
  (d3dx9, msvcp, xaudio… ~190 Mo par jeu) y sont des liens vers Proton
  (`PROTON_DLL_COPY` vide) ; `ENV=PROTON_DLL_COPY=<motifs>` dans l'autorun.cmd
  pour un jeu qui doit les remplacer.
  Le numéro Steam du jeu, lu dans ses `steam_appid.txt`, est donné à Proton comme
  le fait Steam : ses correctifs propres au jeu s'appliquent (480, le jeu de test
  de Steam, est ignoré). `ENV=GAMEID=umu-default` pour s'en passer.
- **Image sans prefix** (jeu PC emballé seul) : prefix créé à part
  (`saves/<jeu>/pfx`) par Proton via umu
  (la famille choisie par `PROTON_DEFAULT`, sinon le GE-Proton le plus récent, sinon
  proton-cachyos, sinon UMU-Proton).
  GE-Proton d'abord, au bureau comme sous gamescope : un jeu qui change de Proton
  recalcule ses shaders. En contrepartie, GE-Proton passe la DualSense en hidraw,
  sans vibration en mode XInput ; proton-cachyos et UMU-Proton la gèrent par leur
  SDL, vibration comprise : `PROTON=proton-cachyos` pour un jeu qui en a besoin
  (jamais sous gamescope). **Sous gamescope** (mode jeu du Steam Deck, Big Picture de
  SteamOS : `GAMESCOPE_WAYLAND_DISPLAY=gamescope-N`, pas une session Moonshine,
  qui y met `wayland-N`), proton-cachyos pris par défaut
  est remplacé par GE-Proton, sinon par UMU-Proton : proton-cachyos y pose l'image sur
  une fenêtre enfant que gamescope rejette (écran noir, `waylandres but no win`
  au journal), et couper sa couche WSI délave les couleurs d'un écran HDR.
  `PROTON=` l'emporte toujours. Un protonfixes qui plante sur un numéro Steam
  seul (UMU-Proton 11.0-2e) reçoit `umu-<numéro>` : le jeu démarre, sans son
  correctif propre. Le lanceur ramène la pile à 8 Mo si elle est illimitée (cas de
  Docker sur Unraid) : sans quoi proton-cachyos ne démarre pas, et les jeux
  32 bits sous wine-tkg manquent de mémoire. `WINE=tkg` dans l'autorun.cmd
  pour garder wine-tkg. Un prefix Wine déjà présent dans les sauvegardes est
  gardé sous Wine (Proton ne sait pas le convertir) : `--clear "<jeu>"` (garde
  `drive_c/users`) pour passer sous Proton.
- **Autres prefixes** (jeux arcade Batocera) : wine-tkg, puis wine-ge/lutris, puis
  wine-proton, puis le Wine du système — les chemins Batocera (`/usr/wine/...`)
  sont pris en charge. Certains jeux 32 bits échouent sous wine-tkg (non WoW64)
  mais passent avec le Wine WoW64 du système : `WINE=system` dans leur
  autorun.cmd. Batocera ignore cette valeur.

### Icône de bureau (--tray)

`wsquashfs-launcher --tray` affiche une icône dans la zone de notification (KDE, XFCE,
Cinnamon… ; sous GNOME, l'extension AppIndicator). Son menu montre si l'agent tourne, le
démarre ou l'arrête, lance une synchro, ouvre le manager (si celui-ci a donné l'adresse de son interface ; par le portail du bureau, `xdg-open` en secours), associe une machine (le code
`wsq://…` part dans le presse-papiers), quitte un jeu en cours (« Quitter : <jeu> », visible seulement pendant une partie, comme `--stop`), relance un des quinze derniers jeux lancés sur la machine, fait le
diagnostic, le ménage et la mise à jour. Les résultats arrivent en notifications. À son lancement, l'icône démarre l'agent s'il ne tourne pas : avec `--tray on`, l'agent est donc lancé à chaque ouverture de session.

```bash
wsquashfs-launcher --tray           # l'icône, en arrière-plan (une seule à la fois)
wsquashfs-launcher --tray stop      # l'arrêter
wsquashfs-launcher --tray on        # la lancer à l'ouverture de session (elle lance l'agent)
wsquashfs-launcher --tray off       # ne plus la lancer à l'ouverture de session
```

« Settings… » ouvre une fenêtre de réglages, sans passer par un terminal : Proton par défaut de
la machine (`PROTON_DEFAULT`), composants à installer (GE-Proton, Proton-CachyOS, umu, OptiScaler,
FSR4, GXVK : ce que fait `--setup <composant>`), dossiers roms où l'agent installe des jeux, icône à
l'ouverture de session, et installation complète (`--setup`, dans un terminal). Rien n'est changé
avant « Appliquer ». Une famille de Proton absente est installée d'abord ; si l'installation échoue,
l'ancien choix reste. La fenêtre demande `qml6`, installé avec Plasma (`qt6-declarative` sur Arch ;
sur Debian, `qml-qt6` et les modules `qml6-module-qtquick-controls`, `-layouts` et `-dialogs`).

Quitter l'icône n'arrête ni l'agent ni les jeux. Si le bus de session D-Bus
tombe, l'icône revient d'elle-même quand il répond de nouveau (elle s'arrête s'il reste absent 2 minutes). `--setup uninstall` retire le lancement
à l'ouverture de session.

### Miniatures des .wsquashfs

Une image peut porter son illustration (jaquette ou icône, au format PNG, JPEG, ICO ou
WebP, gardée telle quelle) à sa racine, sous `.wsquashfs/cover`. Le gestionnaire de
fichiers l'affiche en miniature :

- `--pack <dossier> [sortie] cover jaquette.png` l'ajoute à la création de l'image ;
- le manager l'ajoute à chaque reconstruction (jaquette d'EmulationStation, sinon
  icône de l'exécutable de `CMD=`) ;
- `--setup` installe `~/.local/share/thumbnailers/wsquashfs.thumbnailer`, qui la lit
  par le lecteur intégré au lanceur, sans monter l'image.

Fonctionne avec Thunar (XFCE, par tumbler ; limite de 2 Gio levée pour tumbler 4.17 et
plus récent), Nautilus, Nemo, Caja et Dolphin quand KIO lit les fichiers `.thumbnailer`
(vérifié avec KIO 6.32 ; les versions plus anciennes, comme celle du Steam Deck, ne les
lisent pas). Sous Dolphin, une image placée sur un montage réseau ou FUSE (NFS, SMB, shfs
d'Unraid…) n'a pas de miniature tant que la limite « fichiers distants » (Configurer
Dolphin → Généralités → Aperçus, clé `MaximumRemoteSize` de `kdeglobals`) reste à 0, sa
valeur par défaut. Les images sans illustration gardent l'icône du type de fichier.

### Sauvegardes (comme Batocera)

| Variable | Description | Exemples |
|---|---|---|
| `SAVEDIR` | Dossier de sauvegarde du jeu, relié à `saves/<système>/<jeu>` (à côté de `roms/`). Les sauvegardes packagées y sont copiées sans jamais écraser l'existant. Chemin relatif au prefix : un chemin absolu ou avec `..` est ignoré (comme pour `SAVEFILES`) | `drive_c/game/saves` |
| `SAVEFILES` | Fichiers de sauvegarde (séparés par `;`, relatifs au prefix), reliés au même dossier | `drive_c/game/save.dat;drive_c/game/cfg.ini` |

#### Synchroniser entre machines

Les sauvegardes d'un jeu peuvent passer d'une machine à l'autre (SteamBox,
AIBox, Steam Deck) par une commande lancée à la main, sans serveur central. Avec
[wsquashfs-manager](#synchro-automatique-avec-le-manager), elles suivent aussi toutes seules.

```bash
# Une fois. Sur la machine B : affiche le code wsq://… et attend l'association
wsquashfs-launcher --pair
# Sur la machine A : enregistre B avec ce code (--pair de B se ferme alors)
wsquashfs-launcher --sync wsq://…
# Sur B, pour les synchros suivantes : l'agent tourne en arrière-plan
wsquashfs-launcher --agent                   # --agent stop l'arrête, --agent status le montre
wsquashfs-launcher --agent on                # Steam Deck : démarré par systemd, Big Picture compris (--agent off)

# Ensuite, sur A : les jeux présents des deux côtés, avec chaque machine joignable
wsquashfs-launcher --sync
wsquashfs-launcher --sync "Nom du jeu"       # un jeu, copié même s'il manque en face
wsquashfs-launcher --sync status             # ce qui serait fait, sans rien changer
wsquashfs-launcher --sync forget <machine>   # retirer une machine (côté A)
# Sur B : couper l'accès d'une machine (--pair forget), ou de toutes (--pair reset)
wsquashfs-launcher --pair forget <machine>

# D'autres sauvegardes : un dossier quelconque, déclaré sur chaque machine (même
# nom ; chemin propre à la machine, donné à partir du dossier personnel),
# puis synchronisé comme un jeu
wsquashfs-launcher --sync dir add hookshot .local/share/hookshot/save
wsquashfs-launcher --sync dir                # dossiers déclarés et jeux Switch d'Eden
wsquashfs-launcher --sync dir forget hookshot   # retire la déclaration (fichiers gardés)
wsquashfs-launcher --sync "dossier:hookshot"    # ce dossier seulement
```

##### Synchro automatique avec le manager

Quand wsquashfs-manager est joignable, il
déclare lui-même la machine (port 8790, HTTPS, certificat épinglé). `wsquashfs-launcher
--sync auto on` fait alors partir la partie vers le manager à la sortie de chaque jeu,
si elle a changé depuis le dernier envoi. Le manager peut aussi pousser la version la
plus récente vers une machine en retard dont la synchro auto est activée, seulement si elle
n'a pas de partie non envoyée (sinon le conflit se règle dans le manager). Pour recevoir,
l'agent doit être lancé (`--agent`). Un jeu en cours refuse la réception, qui sera retentée à la fin
de la partie. Le manager n'interroge jamais les machines à intervalle régulier : il réagit quand l'une
démarre son agent, sort de veille, finit une partie ou envoie une sauvegarde. Sans
manager (éteint, hors réseau) le jeu se termine normalement avec une ligne d'information.
`--sync auto` montre l'état, `--sync auto off` le désactive ; le réglage est gardé dans
`sync.json`, un script de démarrage peut donc le répéter sans risque. L'envoi n'a pas
besoin de l'agent (c'est le lanceur qui appelle le manager) ; sans agent, le manager ne
voit simplement pas la machine (pastille « auto », envois vers elle), ce que
`--sync auto` signale.

**Premier lancement d'un jeu sur une machine** (synchro automatique activée) : quand son prefix
vient d'être créé, le lanceur demande au manager s'il a une sauvegarde de ce jeu et la récupère
avant de lancer le jeu. Une sauvegarde déjà présente ici n'est jamais touchée. Sans réponse du
manager, le jeu part sur une nouvelle partie. Avec Proton, qui ne crée le prefix qu'en lançant le jeu,
la sauvegarde est posée juste avant.

**Sortie de veille** (Steam Deck) : rien à activer de plus. L'agent en marche (en mode Jeu, lancé par
systemd : `--agent on`) attend que le système annonce le réveil, sans rien interroger. La machine attend
alors le réseau (1 minute au plus) et fait la synchro avec le manager dans les deux sens, pour les jeux
présents ici. Une partie jouée hors ligne et jamais envoyée part à ce moment-là. Le résultat est dans le
journal de l'agent (`--agent status` donne son chemin).

- **Code à usage unique** : le code `wsq://…` ne sert qu'à une association, pendant
  les 10 minutes d'attente de `--pair`. Chaque machine associée a son propre jeton
  (l'agent n'en garde que l'empreinte) ; `--pair forget` coupe une machine sans
  toucher aux autres.

- **Entre deux machines : réseau local** : elles doivent se joindre directement
  (même réseau, agent lancé sur celle qui reçoit).
- **Avec le manager, hors de chez soi aussi** : s'il a une adresse publique (ses
  Réglages), il la donne à chaque machine avec son adresse privée. Le lanceur
  essaie la privée, puis la publique si elle ne répond pas : envoi à la sortie
  d'un jeu et `--sync` marchent alors de partout. Le manager, lui, ne peut pas
  joindre une machine absente : ses envois attendent son retour.
- Synchroniser **avant de partir** et **en rentrant**.
- **Jeux d'un seul côté** : `--sync` sans jeu ne touche pas un jeu qui n'a de
  sauvegardes que sur une des deux machines (AIBox ou le Deck n'ont qu'une
  partie des jeux) ; il les compte en une ligne. `--sync "Nom du jeu"` le copie
  sur l'autre machine.
- Ce qui est synchronisé : Documents, Saved Games et AppData des profils
  Windows du prefix, comme `--save`, y compris le profil commun `Public`
  (émulateurs Steam : `Public/Documents/Steam/RUNE/<appid>`…). Les caches sont exclus.
  Agents plus anciens que la version 14 : ils refusent une archive qui contient
  `Public`, mettre à jour tous les clients.
- **Première synchro** (aucun état commun) : la copie qui contient une partie
  gagne sur une copie sans partie, sinon la plus lourde (à moins de 10 % d'écart,
  la plus récente) ; taille inconnue (machine d'agent < 21) : conflit. Taille,
  date et contenu sont ceux de la partie, sans journaux ni caches
  (`contract/cases/save-noise.yaml`). La version d'ici remplacée est archivée dans
  le dossier `backups` (`~/.local/share/wsquashfs/backups`), dont `--clean` ne
  garde que les 3 dernières archives.
- **Conflit** (les deux machines ont changé depuis la dernière synchro) : rien
  n'est écrasé, la copie d'ici part au manager, où l'on départage.
- **Sortie d'un jeu** : une copie sans partie (seulement des journaux ou des
  caches, par exemple un premier lancement) n'est pas envoyée au manager.
- **Limites** : les jeux qui sauvegardent hors de leur prefix (dossier
  SAVEDIR ou SAVEFILES, registre Windows) ne sont pas synchronisés. Le jeu doit
  être arrêté sur les deux machines.
- **Dossiers déclarés** (`dossier:<nom>`) : tout le dossier est copié tel quel.
  Il suffit de le déclarer sur une machine : il se propage comme une sauvegarde.
  Une machine qui le reçoit sans l'avoir déclaré (`--sync "dossier:<nom>"`, ou
  envoi du manager) le déclare elle-même, sous le même nom et au même chemin à
  partir de son dossier personnel. Sinon, elle n'est jamais touchée.
- **Jeux Switch (Eden)** : synchronisés d'office, **jeu par jeu**
  (`switch:<TitleID>`), depuis `~/.local/share/eden/nand/user/save/` (Flatpak
  aussi ; `WSQUASHFS_EDEN_DIR` pour un autre emplacement). Chaque machine a son
  propre profil Eden : la sauvegarde va dans celui qui a le plus de jeux (lancer
  Eden une fois sur une machine neuve). Le nom des jeux vient des dossiers de
  ROM (ceux d'Eden et `switch/`, `switch2/` des roms de l'agent) : `gamelist.xml`
  (TitleID dans `<path>`), puis les noms de fichiers `Nom [TitleID][v0].nsp` ;
  sinon le TitleID. Refusé tant qu'Eden tourne.

### Variables d'optimisation

| Variable | Description | Valeurs |
|---|---|---|
| `DXVK` | DirectX 8-11 → Vulkan (activé par défaut) | `0` / `1` |
| `VKD3D` | DirectX 12 → Vulkan (activé par défaut) | `0` / `1` |
| `D7VK` | DirectDraw / DirectX 7 → Vulkan via d7vk (activé par défaut) | `0` / `1` |
| `GXVK` | Jeux 3dfx Glide → Vulkan (`--setup gxvk`) ; le `glide*.dll` livré avec le jeu passe avant : le retirer pour essayer (désactivé par défaut) | `0` / `1` |
| `VIRTUAL_DESKTOP` | Bureau virtuel Wine | `1920x1080` |
| `FPS_LIMIT` | Images par seconde au plus, jeux Direct3D (DXVK, VKD3D, d7vk) ; sans effet sur OpenGL et Vulkan | `60` |
| `DXVK_HUD` | Informations DXVK à l'écran (Direct3D 8 à 11) | `1`, `fps,gpuload` |
| `WAYLAND` | Pilote d'affichage ; vide : choix du runner et de la session | `1` (Wayland) / `0` (X11) |
| `ESYNC` | Event synchronization | `0` / `1` |
| `FSYNC` | Futex synchronization | `0` / `1` |

### Réglages par couches

Chaque clé vient de la couche la plus forte qui la définit (même format
`CLÉ=valeur` partout ; Batocera ne lit que l'`autorun.cmd`) :

| # | Couche | Fichier | |
|---|---|---|---|
| 1 | défauts du lanceur | — | |
| 2 | machine | `~/.config/wsquashfs/defaults.autorun` | facultatif |
| 3 | machine | variables `WSQUASHFS_*` (DXVK, D7VK, NVAPI, VKREFLEX, FSR, FSR4, OPTISCALER, HIDRAW, VIRTUAL_DESKTOP, EXIT_GRACE, FPS_LIMIT, DXVK_HUD, WAYLAND, GXVK) | |
| 4 | dossier | `<dossier du jeu>/.defaults.autorun` (caché) : tous les jeux du dossier ; l'ancien nom `_defaults.autorun` est lu s'il est seul | facultatif |
| 5 | image | `autorun.cmd` | |
| 6 | surcharge | `<jeu>.wsquashfs.autorun`, à côté de l'image | facultatif |
| 7 | ligne de commande | `--set CLÉ=valeur` | facultatif |

- `CLÉ=` vide dans les couches 4 à 7 : retour à la valeur des couches 1 à 3.
- `ENV=` se **fusionne** variable par variable : `NOM=valeur` ajoute ou
  remplace, `-NOM` retire une variable d'une couche plus faible, `ENV=` vide
  les retire toutes.
- `WSQUASHFS_HIDRAW` reste prioritaire sur tout.
- Le lancement annonce les couches présentes ; `--show` donne la valeur
  finale de chaque clé et sa couche.

Surcharge : essayer un réglage tout de suite, sans reconstruire l'image.
Exemple : ajouter une variable aux `ENV=` de l'image sans les recopier :

```
# MonJeu.wsquashfs.autorun
ENV=PROTON_DISABLE_NVAPI=1
```

Réglage commun à un dossier, par exemple tous les jeux de `roms/arcade/` :

```
# roms/arcade/.defaults.autorun
DXVK=0
```

Une fois un réglage de surcharge validé, l'inscrire dans l'image
(wsquashfs-manager le fait en une action) et supprimer la surcharge.

### Exemples

```cmd
# Jeu simple
DIR=Game
CMD=game.exe -fullscreen
```

```cmd
# Jeu 3D avec optimisations
DIR=Game
CMD=game.exe
WINE=9.0
ARCH=win64
DXVK=1
ESYNC=1
```

```cmd
# Jeu DirectX 12
DIR=bin
CMD=launcher.exe
VKD3D=1
FSYNC=1
```

```cmd
# Chemin avec espaces
DIR=drive_c/Program Files/Mon Jeu
CMD="Mon Jeu.exe" --lang fr
DXVK=1
```

Voir [autorun.cmd.example](autorun.cmd.example) pour plus d'exemples.

## Architecture des données

```
$HOME/
├── .local/share/wsquashfs/
│   └── saves/
│       ├── game1/          # Comme le compatdata de Steam :
│       │   ├── pfx/        #   prefix (WINEPREFIX), ou upperdir d'une image qui en contient un
│       │   └── game/       #   upperdir d'une image qui ne contient que le jeu
│       ├── game2/
│       └── .work/          # Workdir overlay, même disque que les sauvegardes
└── .cache/wsquashfs/
    ├── mnt/                # Image montée (lecture seule, mode overlay)
    ├── wine/               # Le jeu vu par Wine : overlay, ou copie de travail (mode copy)
    │   └── game1/
    │       └── .wsquashfs_cache   # Empreinte source pour détection de changement
    └── ns/                 # Échange avec le lanceur en namespace, le temps d'une partie
```

## Fonctionnement

### Montage de l'image

Le lanceur lit lui-même les images squashfs (lecteur FUSE intégré, en Go,
comme le runtime des AppImage) : ni `squashfuse` ni `squashfuse_ll` ne sont
nécessaires. C'est ce qui permet le mode overlay sur SteamOS, où
`fusermount3`, `fuse-overlayfs` et l'overlay noyau sont présents mais pas
squashfuse. Le lanceur se relance avec `--serve-image` (commande interne) ;
ce processus sert l'image jusqu'au démontage. Hors namespace, le montage passe
par `fusermount3` (paquet `fuse3`) ; dans le namespace, il n'en a pas besoin.
Lecture seule. Les attributs étendus de l'image sont exposés comme le faisait
squashfuse : 115 images sur 318 en portent (anciennes images Batocera,
`user.DOSATTRIB` où Wine range les attributs Windows caché/système/archive), et
Wine les relit à travers l'overlay, noyau ou fuse-overlayfs.

### Mode overlay noyau (par défaut quand l'environnement le permet)

Depuis Linux 5.11, un utilisateur peut monter l'overlay du noyau dans son
propre namespace utilisateur, sans privilège. Le lanceur se relance dans un
tel namespace (`unshare --map-current-user --mount --keep-caps`), y monte
l'image (lecteur intégré, options `uid`/`gid` : tous les fichiers de l'image
appartiennent à l'utilisateur, qu'ils soient à root comme dans les paquets
Batocera ou à un autre UID), puis l'overlay du noyau par-dessus. Wine est
lancé sans les capacités du namespace.

- Une seule couche FUSE au lieu de deux. Lectures aléatoires en parallèle
  (chargement d'un niveau) environ 5 fois plus rapides que fuse-overlayfs,
  mesuré en octobre sur un jeu récent à gros assets, avec squashfuse_ll ; la
  lecture séquentielle pure y était plus lente (1,5 Go/s contre 3,7 Go/s). Le
  lecteur intégré qui l'a remplacé (16/11) décompresse d'avance en parallèle :
  lecture séquentielle de gros fichiers plus rapide que squashfuse_ll,
  métadonnées 2 fois plus rapides, accès aléatoire équivalent ; milliers de
  petits fichiers déjà en cache environ 1,7 fois plus lents.
- Les sauvegardes s'écrivent à la vitesse du disque.
- Les montages sont invisibles hors du namespace et disparaissent avec lui :
  rien d'orphelin après un plantage.
- `--umount` arrête la partie (SIGTERM au lanceur du jeu), `--list` la voit
  « en cours ». `--stop` l'arrête aussi, en laissant la partie finir
  normalement (synchro des sauvegardes).

Ce mode est essayé à chaque lancement. Tout échec retombe sur fuse-overlayfs :
namespaces refusés, sauvegardes sur
un système de fichiers sans attributs `user.*` ou sur un overlay, etc.
`--doctor` indique s'il est disponible et pourquoi. `WSQUASHFS_OVERLAY=fuse`
impose fuse-overlayfs, `WSQUASHFS_OVERLAY=kernel` interdit le repli.
`--mount` utilise toujours fuse-overlayfs, parce que le montage doit survivre
au lanceur.

Un dossier `.pc` fait l'inverse : fuse-overlayfs d'abord (propriétaire ramené
à l'utilisateur, inodes 32 bits sur shfs), l'overlay noyau seulement en repli,
avec le dossier lui-même comme couche basse. C'est le cas sous un bac à sable
qui pose `NoNewPrivs` (bwrap, dont celui de Moonshine pour Steam) :
`fusermount3` n'y est plus setuid et fuse-overlayfs ne peut plus monter. Les
fichiers du dossier doivent alors appartenir à l'utilisateur, sinon le noyau
refuse de les recopier dans les sauvegardes. `WSQUASHFS_OVERLAY=fuse` coupe ce
repli.

Les deux overlays partagent les mêmes sauvegardes. fuse-overlayfs lit le
format du noyau, et les marqueurs propres à fuse-overlayfs (dossiers
opaques `.wh..wh..opq`, fichiers supprimés `.wh.<nom>`) sont convertis avant
chaque montage noyau.

### Mode overlay FUSE (repli)

1. le lanceur monte le `.wsquashfs` en lecture seule (`mnt/`)
2. `fuse-overlayfs` crée une vue lecture/écriture (`wine/`) combinant :
   - lowerdir : le squashfs monté (RO)
   - upperdir : `saves/<jeu>/game/` pour un jeu seul, `saves/<jeu>/pfx/` pour
     une image qui contient le prefix (RW — seules les modifications)
   - workdir : métadonnées overlay, dans `saves/.work/<jeu>/` — toujours sur
     le même système de fichiers que les sauvegardes (NAS, autre disque,
     volume Docker), sans quoi Wine ne peut rien y écrire
3. Wine exécute le jeu depuis `wine/`
4. À la sortie : démontage automatique, sauvegardes conservées dans `saves/`

### Mode copy (Docker / FUSE bloqué)

1. le contenu de l'image montée (ou `unsquashfs` sans FUSE) est copié dans `wine/<jeu>/`
2. Un fichier `.wsquashfs_cache` (taille + mtime de la source) marque le cache comme valide
3. Wine exécute le jeu depuis `wine/<jeu>/`
4. Le prefix est dans `saves/<jeu>/pfx/` ; dans `wine/<jeu>/` si l'image le
   contient (persistant entre sessions)
5. `--clean` supprime les copies de travail (libère l'espace) ; `drive_c/users` est
   mis de côté et repris à l'extraction suivante, comme lors d'un changement d'image

## Structure du projet

```
wsquashfs-launcher/
├── .github/workflows/ci.yml    # Vérifications, tests et publication des releases
├── go.mod, go.sum              # Module Go (racine du dépôt)
├── cmd/wsquashfs-launcher/     # Sources Go de l'exécutable et tests unitaires
├── internal/                   # Paquets Go : imagefs (lecteur squashfs, FUSE), ui (affichage, lipgloss), setup (installeur --setup), download (curl/wget, SHA-256), filetree (copie, recherche), savesync (synchro `--sync` des sauvegardes : cœur local, client HTTPS, dossiers déclarés, jeux Switch), agent (agent HTTPS de la machine : `--agent`, `--pair`, API `/v1/...`)
├── autorun.cmd.example         # Exemple de configuration
├── install.sh                  # Installation (Debian/Ubuntu, Arch/CachyOS)
├── Dockerfile                  # Image Docker (wine-tkg, DXVK, VKD3D, d7vk)
├── docker-compose.yml          # FUSE, GPU, X11, son, volumes de sauvegardes
├── run-docker.sh               # Lance un jeu dans le conteneur
├── test-setup.sh               # Vérification (--doctor + Docker)
├── tests/                      # Tests de non-régression (make test)
├── tools/                      # fakeping-dinput8
├── Makefile
├── CONTRIBUTING.md
└── LICENSE
```

## Résolution de problèmes

### FUSE bloqué dans un conteneur

```
fusermount3: mount failed: Operation not permitted
```

Le script bascule automatiquement sur `unsquashfs`. Si celui-ci est absent :

```bash
apt-get install squashfs-tools
```

Pour activer FUSE dans le conteneur (mode overlay, recommandé) :
`docker-compose.yml` passe déjà `/dev/fuse` et `privileged: true` ; en
`docker run` : `--device /dev/fuse --cap-add SYS_ADMIN`.

### Overlay noyau indisponible

`wsquashfs-launcher --doctor` donne la cause, et chaque lancement l'affiche
(`Overlay noyau : indisponible, …`) avant de passer à fuse-overlayfs. Le jeu
fonctionne dans les deux cas. Causes fréquentes :

- **sauvegardes sur un système de fichiers à casse ignorée possible** (ext4 avec
  casefold : `/home` de SteamOS) : Wine marque les dossiers qu'il crée (`drive_c`…)
  insensibles à la casse, l'overlay noyau transmet ce marqueur aux sauvegardes puis
  refuse d'y chercher quoi que ce soit (« parent wrong casefold », ESTALE). Le
  lanceur passe directement à fuse-overlayfs, qui ne transmet pas ce marqueur.
- **namespaces refusés** : profil seccomp par défaut de Docker (`privileged:
  true` ou `--security-opt seccomp=unconfined` les autorise), AppArmor
  (Ubuntu 24.04 : `kernel.apparmor_restrict_unprivileged_userns`), ou sysctl
  `user.max_user_namespaces=0`.
- **sauvegardes sur un système de fichiers inadapté** : l'upperdir doit gérer
  les attributs `user.*`, et ne peut pas se trouver sur un overlay. En
  conteneur, les sauvegardes doivent donc être sur un volume, et non dans le
  système de fichiers du conteneur.

### Wine ne trouve pas l'affichage

```
Make sure that your X server is running and that $DISPLAY is set correctly.
```

```bash
# Autoriser l'utilisateur courant (run-docker.sh le fait le temps du jeu)
xhost +SI:localuser:$(id -un)

# Vérifier DISPLAY
echo $DISPLAY
```

### Réinitialiser un jeu (mode copy)

```bash
# Supprimer uniquement le cache d'un jeu
wsquashfs-launcher --clean "Nom du Jeu"

# Supprimer tous les caches (drive_c/users est repris à l'extraction suivante)
wsquashfs-launcher --clean
```

## Licence

MIT — voir [LICENSE](LICENSE).

<!-- TASKPLANNER:ATTRIBUTION:START -->
This project uses [TaskPlanner](https://github.com/smekai/taskplanner) for task planning.
<!-- TASKPLANNER:ATTRIBUTION:END -->
