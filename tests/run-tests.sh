#!/usr/bin/env bash
#
# Tests de non-régression de wsquashfs-launcher.
#
# Chaque scénario lance le vrai script dans un HOME isolé, avec de vrais
# montages FUSE (image par le lanceur, fuse-overlayfs) mais un faux Wine, un faux
# Proton et un faux umu-run qui journalisent leurs appels (arguments et
# variables d'environnement) au lieu de lancer quoi que ce soit. La trace
# complète (sorties standard et d'erreur, codes de retour, appels Wine,
# arborescence des sauvegardes et du cache) est comparée à
# tests/expected.out.
#
# Usage :
#   tests/run-tests.sh            exécute les tests, affiche les différences
#   tests/run-tests.sh --update   réécrit tests/expected.out (après un
#                                 changement de comportement voulu : relire
#                                 le diff avant de commiter)
#   tests/run-tests.sh --keep     garde le dossier de travail
#
# Codes de retour : 0 réussite, 1 différences, 77 prérequis absents.

set -u

TESTS_DIR=$(dirname "$(realpath "$0")")
LAUNCHER=$(realpath "${WSQUASHFS_LAUNCHER:-${TESTS_DIR}/../wsquashfs-launcher}")
EXPECTED="${TESTS_DIR}/expected.out"
UPDATE=false
KEEP=false
for arg in "$@"; do
    case "$arg" in
        --update) UPDATE=true ;;
        --keep)   KEEP=true ;;
        *) echo "Usage : $0 [--update] [--keep]" >&2; exit 2 ;;
    esac
done

# ── Prérequis ──────────────────────────────────────────────────────────

missing=()
for tool in fuse-overlayfs mksquashfs unsquashfs getfattr setfattr flock fusermount3 tar zstd; do
    command -v "$tool" &>/dev/null || missing+=("$tool")
done
[[ -w /dev/fuse ]] || missing+=("/dev/fuse (accès en écriture)")
if ((${#missing[@]})); then
    echo "Tests ignorés, prérequis absents : ${missing[*]}" >&2
    exit 77
fi
ROOT=$(mktemp -d "${TMPDIR:-/tmp}/wsquashfs-tests.XXXXXX")
OUT="${ROOT}/actual.out"
BG_PIDS=()

# shellcheck disable=SC2317  # appelée par trap
finish() {
    local m pid
    for pid in "${BG_PIDS[@]}"; do kill "$pid" 2>/dev/null; done
    # Agent de la machine simulée B (scénarios sync-*) : arrêté même si le scénario a échoué
    if [[ -n "${SYNC_AGENT_B:-}" ]]; then
        env HOME="$ROOT/syncB/home" XDG_CONFIG_HOME="$ROOT/syncB/config" "$LAUNCHER" --agent stop >/dev/null 2>&1
    fi
    # Montages restés en place (test interrompu)
    mount | grep -F "$ROOT" | sed -E 's/^[^ ]+ on (.*) type .*/\1/' | sort -r \
        | while IFS= read -r m; do fusermount3 -uz "$m" 2>/dev/null; done
    if [[ "$KEEP" == true ]]; then
        echo "Dossier de travail : $ROOT"
    else
        rm -rf "$ROOT"
    fi
}
trap finish EXIT

# ── Environnement isolé ────────────────────────────────────────────────

# Réglages hérités de la machine : tous oubliés. XDG_CONFIG_HOME (défini par GitHub
# Actions) faisait lire et écrire la vraie configuration, hors de $HOME (18/12).
for var in "${!XDG_@}" "${!WSQUASHFS_@}"; do unset "$var"; done
export HOME="${ROOT}/home"
export WSQUASHFS_CACHE="${ROOT}/cache" WSQUASHFS_SAVES_DIR="${ROOT}/saves"
export FAKELOG="${ROOT}/wine.log"
export USER=wsqtest
export LANG=C
unset LC_ALL NO_COLOR CLICOLOR CLICOLOR_FORCE TERM COLORTERM \
      WINEDEBUG WINEDLLOVERRIDES WINEPREFIX WINEARCH WINEUSERNAME DISPLAY WAYLAND_DISPLAY \
      GAMEID PROTONPATH WSQUASHFS_UMU WSQUASHFS_HIDRAW WSQUASHFS_DXVK WSQUASHFS_D7VK \
      WSQUASHFS_VIRTUAL_DESKTOP WSQUASHFS_BATOCERA_SAVES SUDO_USER \
      WSQUASHFS_NVAPI WSQUASHFS_VKREFLEX WSQUASHFS_FSR WSQUASHFS_FSR4 \
      DXVK_STATE_CACHE_PATH __GL_SHADER_DISK_CACHE_PATH __GL_SHADER_DISK_CACHE_SIZE
FAKEBIN="${ROOT}/bin"
mkdir -p "$HOME" "$FAKEBIN"
# Faux sysfs hidraw vide par défaut : une manette Sony branchée sur la
# machine de test changeait la trace (17/10). Les scénarios hidraw
# désignent le leur (HIDRAW_SYSFS="$ROOT/sysfs").
export HIDRAW_SYSFS="${ROOT}/no-sysfs"
# Même principe pour les GPU : sysfs DRM vide par défaut (aucun fournisseur),
# les scénarios GPU désignent leur faux sysfs (drm-amd, drm-nvidia, drm-both).
export WSQUASHFS_DRM_SYSFS="${ROOT}/no-drm"
# RADV (ICD Vulkan) : absent par défaut, présent pour doctor-amd. Sans ce
# réglage, --doctor lirait /usr/share/vulkan de la machine de test.
export WSQUASHFS_VK_ICD_DIR="${ROOT}/icd-none"
mkdir -p "$WSQUASHFS_VK_ICD_DIR" "${ROOT}/icd"
echo '{}' > "${ROOT}/icd/radeon_icd.x86_64.json"
# FSR4 : une fausse amdxcffx64.dll pour le scénario FSR4=1 ; un dossier vide sinon.
mkdir -p "${ROOT}/fsr4" "${ROOT}/no-fsr4"
printf 'MZ fake amdxcffx64\n' > "${ROOT}/fsr4/amdxcffx64.dll"
mkdir -p "$WSQUASHFS_DRM_SYSFS"
for drm in amd:1002 nvidia:10de; do
    mkdir -p "${ROOT}/drm-${drm%%:*}/card0/device"
    echo "0x${drm##*:}" > "${ROOT}/drm-${drm%%:*}/card0/device/vendor"
done
# Machine mixte : une carte NVIDIA (card0) et une AMD (card1, iGPU ou second GPU).
mkdir -p "${ROOT}/drm-both/card0/device" "${ROOT}/drm-both/card1/device"
echo 0x10de > "${ROOT}/drm-both/card0/device/vendor"
echo 0x1002 > "${ROOT}/drm-both/card1/device/vendor"
# fuse-overlayfs imposé : la trace ne dépend pas de la machine (namespaces
# permis ou non). L'overlay noyau a ses scénarios, en fin de fichier.
export WSQUASHFS_OVERLAY=fuse
# Rien de la machine : runners Wine/Proton, DXVK et DLL de Wine du système
# (/opt, /usr/wine, /usr/share/steam…) sont cherchés sous une racine vide,
# et le PATH (sysbin, plus bas) n'a ni Wine, ni Proton, ni umu du système.
# Avant (01/11), ceux de SteamBox entraient dans la trace.
export WSQUASHFS_SYSROOT="${ROOT}/sysroot"
mkdir -p "$WSQUASHFS_SYSROOT"
# Nom d'hôte : une machine simulée s'annonce sous ce nom (--sync l'affiche) ;
# normalize le remplace par HOTE. Trop court pour être unique : ignoré.
# Lu dans /proc : la commande hostname manque dans SteamBox (13/11).
SYNC_NAME=$(cat /proc/sys/kernel/hostname 2>/dev/null || true)
SYNC_HOST=$SYNC_NAME
((${#SYNC_HOST} >= 6)) || SYNC_HOST="@aucun-nom-d-hote@"

# mkwine <racine> : faux runner Wine (classique, avec i386-unix) dont bin/wine
# journalise ses appels ; wineboot crée un prefix minimal.
mkwine() {
    mkdir -p "$1/bin" "$1/lib/wine/i386-unix" "$1/lib/wine/x86_64-windows" \
             "$1/lib/wine/i386-windows" "$1/share/wine"
    cat > "$1/bin/wine" <<'EOF'
#!/bin/bash
{
  echo "WINE $(basename "$(dirname "$(dirname "$0")")") cwd=${PWD} args:$(printf ' [%s]' "$@")"
  for v in WINEPREFIX WINEARCH WINEDLLOVERRIDES WINEDEBUG WINEUSERNAME WINEESYNC WINEFSYNC LC_ALL \
           PROTON_USE_WINED3D PROTON_DLL_COPY PROTON_SONY_HIDRAW_XINPUT GAMEID PROTONPATH FOO BAR ZED \
           WINE_FULLSCREEN_FSR DXVK_ENABLE_NVAPI DXVK_NVAPI_VKREFLEX DXVK_STATE_CACHE_PATH \
           __GL_SHADER_DISK_CACHE_PATH; do
    [[ -n "${!v+x}" ]] && echo "  $v=${!v}"
  done
} >> "$FAKELOG"
case "$1" in
  --version) echo "wine-9.0 (fake)" ;;
  # Comme Wine : un prefix existant garde son architecture (wineboot -u) ;
  # un nouveau prend WINEARCH. Réécrit sans #arch (avant le 01/11), un
  # prefix win32 passait en win64 dès la première mise à jour.
  wineboot)  mkdir -p "$WINEPREFIX/drive_c/windows/system32" "$WINEPREFIX/drive_c/users/$USER"
             [[ -f "$WINEPREFIX/system.reg" ]] \
                 || printf 'WINE REGISTRY Version 2\n#arch=%s\n' "${WINEARCH:-win64}" > "$WINEPREFIX/system.reg"
             touch "$WINEPREFIX/drive_c/windows/system32/explorer.exe" ;;
  reg|regedit) ;;
  *)
    # Comme Wine : un exécutable absent du prefix vu par le jeu est une erreur
    # (18/11 : l'overlay d'un dossier .pc était remonté sans le dossier).
    for a in "$@"; do
        if [[ "$a" == /* && "${a,,}" =~ \.(exe|bat)$ && ! -f "$a" ]]; then
            echo "  INTROUVABLE $a" >> "$FAKELOG"
            echo "wine: failed to open \"$a\"" >&2
            exit 53
        fi
    done
    # Le jeu : FAKE_LS liste des dossiers du prefix tels que Wine les voit
    # (overlay noyau : depuis le namespace) ; FAKE_SLEEP simule une partie
    # en cours, arrêtée par le faux wineserver -k.
    for d in ${FAKE_LS:-}; do
        echo "  LS $d :$(ls -A "$WINEPREFIX/${d//+/ }" 2>&1 | tr '\n' ' ')" >> "$FAKELOG"
    done
    # Le nom du processus (comm) vient du fichier exécuté, pas de argv[0] :
    # FAKE_COMM passe par un lien portant ce nom. FAKE_DETACH : lanceur qui
    # démarre le jeu puis quitte aussitôt (le faux wineserver -w l'attend).
    if [[ -n "${FAKE_COMM:-}" && -n "${FAKE_SLEEP:-}" ]]; then
        ln -sf "$(command -v sleep)" "$(dirname "$0")/$FAKE_COMM"
        if [[ -n "${FAKE_DETACH:-}" ]]; then
            (exec -a wsq-fake-detached "$(dirname "$0")/$FAKE_COMM" "$FAKE_SLEEP") &
            exit 0
        fi
        exec "$(dirname "$0")/$FAKE_COMM" "$FAKE_SLEEP"
    fi
    [[ -n "${FAKE_SLEEP:-}" ]] && exec -a wsq-fake-game sleep "$FAKE_SLEEP" ;;
esac
exit 0
EOF
    chmod +x "$1/bin/wine"
    printf 'MZ fake builtin\n' > "$1/lib/wine/x86_64-windows/kernel32.dll"
    printf 'MZ fake builtin\n' > "$1/lib/wine/x86_64-windows/explorer.exe"
    printf 'MZ fake builtin\n' > "$1/lib/wine/i386-windows/kernel32.dll"
    printf 'MZ fake builtin\n' > "$1/lib/wine/i386-windows/ddraw.dll"
    echo "[Version]" > "$1/share/wine/wine.inf"
}
TKG="$HOME/.local/share/wsquashfs/wine/wine-tkg-fake"
mkwine "$TKG"
PROTON="$HOME/.local/share/Steam/compatibilitytools.d/GE-Proton9-1"
mkwine "${PROTON}/files"
printf '#!/bin/bash\nexit 0\n' > "${PROTON}/proton"
chmod +x "${PROTON}/proton"
echo "1700000000 GE-Proton9-1" > "${PROTON}/version"

cat > "${FAKEBIN}/wineserver" <<'EOF'
#!/bin/bash
echo "WINESERVER $*" >> "$FAKELOG"
[[ "$1" == "-k" ]] && pkill -f '^wsq-fake-' 2>/dev/null
if [[ "$1" == "-w" ]]; then
    while pgrep -f '^wsq-fake-detached' > /dev/null; do sleep 0.1; done
fi
exit 0
EOF
cat > "${FAKEBIN}/umu-run" <<'EOF'
#!/bin/bash
{
  echo "UMU args:$(printf ' [%s]' "$@")"
  echo "  PROTONPATH=${PROTONPATH:-} GAMEID=${GAMEID:-} WINEPREFIX=${WINEPREFIX:-} PROTON_DLL_COPY=${PROTON_DLL_COPY-unset} PROTON_USE_WINED3D=${PROTON_USE_WINED3D:-}"
} >> "$FAKELOG"
exit 0
EOF
# fuse-overlayfs qui échoue sur demande (FAIL_OVERLAY=1) : mode copy.
cat > "${FAKEBIN}/fuse-overlayfs" <<EOF
#!/bin/bash
[[ -n "\${FAIL_OVERLAY:-}" ]] && exit 1
exec $(command -v fuse-overlayfs) "\$@"
EOF
chmod +x "${FAKEBIN}"/*
# PATH des tests : les faux outils, puis des liens vers ceux de la machine,
# sauf Wine, Proton, umu et winetricks (le lanceur les trouverait par
# command -v : Wine « system »).
SYSBIN="${ROOT}/sysbin"
mkdir -p "$SYSBIN"
IFS=: read -r -a path_dirs <<< "$PATH"
for d in "${path_dirs[@]}"; do
    for f in "$d"/*; do
        name=${f##*/}
        [[ -x "$f" && ! -d "$f" && ! -e "${SYSBIN}/${name}" ]] || continue
        case "$name" in wine*|proton*|umu-run) continue ;; esac
        ln -s "$f" "${SYSBIN}/${name}"
    done
done
unset path_dirs d f name
export PATH="${FAKEBIN}:${SYSBIN}"

# DXVK / VKD3D / d7vk factices
mkdir -p "${ROOT}/dxvk/x64" "${ROOT}/dxvk/x32" "${ROOT}/vkd3d/x64" "${ROOT}/vkd3d/x86" "${ROOT}/d7vk/x32"
for d in d3d9 d3d11 dxgi; do touch "${ROOT}/dxvk/x64/$d.dll" "${ROOT}/dxvk/x32/$d.dll"; done
touch "${ROOT}/vkd3d/x64/d3d12.dll" "${ROOT}/vkd3d/x86/d3d12.dll" "${ROOT}/d7vk/x32/ddraw.dll"
export WSQUASHFS_DXVK_DIR="${ROOT}/dxvk" WSQUASHFS_VKD3D_DIR="${ROOT}/vkd3d" \
       WSQUASHFS_D7VK_DLL="${ROOT}/d7vk/x32/ddraw.dll"

# ── Jeux de test ───────────────────────────────────────────────────────

ROMS="${ROOT}/userdata/roms/win"
mkdir -p "$ROMS"

# Prefix Batocera packagé : DLL native, DLL Wine, lien DXVK cassé, profil
# lié à /userdata, regs/, SAVEDIR, autorun en fin de ligne Windows.
P="${ROOT}/src/Arcade Game.wine"
mkdir -p "$P/drive_c/windows/system32" "$P/drive_c/windows/syswow64" \
         "$P/drive_c/users/steamuser/Documents" "$P/drive_c/Game Dir/Bin" "$P/regs" \
         "$P/drive_c/Game Dir/Saves"
printf '#arch=win64\nWINE REGISTRY Version 2\n' > "$P/system.reg"
printf 'MZ native\n' > "$P/drive_c/windows/system32/d3dx9_42.dll"
printf 'Wine builtin DLL\n' > "$P/drive_c/windows/system32/kernel32.dll"
touch "$P/drive_c/windows/system32/explorer.exe"
ln -s /userdata/system/wine/dxvk/x64/dxgi.dll "$P/drive_c/windows/system32/dxgi.dll"
ln -s /userdata/system/Music "$P/drive_c/users/steamuser/Music"
printf 'MZ' > "$P/drive_c/Game Dir/Bin/Game.EXE"
printf 'MZ' > "$P/drive_c/Game Dir/Bin/Config.exe"
echo "save1" > "$P/drive_c/Game Dir/Saves/slot1"
printf 'REGEDIT4\n' > "$P/regs/a.reg"
printf 'DIR="drive_c/game dir/bin"\r\nCMD=game.exe -fullscreen -w 1\r\nGAME_VERSION=1.2.3\r\nESYNC=1\r\nENV=FOO=bar BAD-VAR=1\r\nSAVEDIR=drive_c\\Game Dir\\Saves\r\nLANG=fr_FR.UTF-8\r\n' > "$P/autorun.cmd"

# Jeu seul (sans prefix), exécutable avec espace, bureau virtuel
S="${ROOT}/src/Solo Game"
mkdir -p "$S/game"
printf 'MZ' > "$S/game/run me.exe"
printf 'CMD="game/run me.exe" --arg\nVIRTUAL_DESKTOP=1280x720\n' > "$S/autorun.cmd"

# Prefix win32 avec un .bat
W="${ROOT}/src/Old32.wine"
mkdir -p "$W/drive_c/windows/system32" "$W/drive_c/game"
printf '#arch=win32\n' > "$W/system.reg"
touch "$W/drive_c/windows/system32/explorer.exe"
printf '@echo off\n' > "$W/drive_c/game/start.bat"
printf 'DIR=drive_c/game\nCMD=start.bat\nDXVK=0\nHIDRAW=1\n' > "$W/autorun.cmd"

# Prefix créé par Proton (config_info)
X="${ROOT}/src/Proton Game.wine"
mkdir -p "$X/drive_c/windows/system32" "$X/drive_c/pg"
printf 'GE-Proton9-1\n/x/share/fonts/\n/x/lib/\n' > "$X/config_info"
printf '#arch=win64\n' > "$X/system.reg"
printf 'MZ' > "$X/drive_c/pg/pg.exe"
printf 'DIR=drive_c/pg\nCMD=pg.exe\nDXVK=0\n' > "$X/autorun.cmd"

# Jeu avec PRE= et ATTACH= : le processus s'appelle hook.exe (FAKE_COMM),
# Pre Fail Game a un PRE qui échoue
H="${ROOT}/src/Hook Game"
mkdir -p "$H/game"
printf 'MZ' > "$H/game/hook.exe"
cat > "$H/game/pre.sh" <<'EOF'
echo "PRE dans $(basename "$PWD")"
touch pre-done
EOF
cat > "$H/game/attach.sh" <<'EOF'
echo "ATTACH GAME_PID=${GAME_PID:+ok}"
EOF
printf 'DIR=game\r\nCMD=hook.exe\r\nPRE=sh pre.sh\r\nATTACH=sh attach.sh\r\n' > "$H/autorun.cmd"
F="${ROOT}/src/Pre Fail Game"
mkdir -p "$F/game"
printf 'MZ' > "$F/game/hook.exe"
printf 'DIR=game\nCMD=hook.exe\nPRE=false\nATTACH=sh attach.sh\n' > "$F/autorun.cmd"
# Jeu à lanceur (FAKE_DETACH) : ATTACH suit le vrai jeu jusqu'au bout et
# laisse un processus derrière elle, arrêté avec elle. ATTACH_PROCESS
# entre guillemets ; ATTACH garde les siens (ligne de commande).
LG="${ROOT}/src/Loader Game"
mkdir -p "$LG/game"
printf 'MZ' > "$LG/game/loader.exe"
cat > "$LG/game/attach me.sh" <<'EOF'
echo "ATTACH GAME_PID=${GAME_PID:+ok}"
(exec -a wsq-attach-child sleep 300) &
while kill -0 "$GAME_PID" 2>/dev/null; do sleep 0.1; done
echo "ATTACH : fin du jeu vue"
EOF
printf 'DIR=game\nCMD=loader.exe\nATTACH="bash" "attach me.sh"\nATTACH_PROCESS="hook.exe"\n' > "$LG/autorun.cmd"

# Runners joints à l'image (runners/<nom>) : jeux seuls, game/game.exe.
# mkjoint <jeu> <autorun> : crée le jeu ; mkproton <dossier> <version> : faux
# Proton (proton + files/bin/wine).
mkjoint() {
    mkdir -p "${ROOT}/src/$1/game"
    printf 'MZ' > "${ROOT}/src/$1/game/game.exe"
    printf 'CMD=game/game.exe\n%b' "$2" > "${ROOT}/src/$1/autorun.cmd"
}
mkproton() {
    mkwine "$1/files"
    printf '#!/bin/bash\nexit 0\n' > "$1/proton"
    chmod +x "$1/proton"
    echo "1700000001 $2" > "$1/version"
}
mkjoint "Joint Game" ""
mkproton "${ROOT}/src/Joint Game/runners/Joint-Proton" Joint-Proton-1
mkjoint "Named Game" 'PROTON=GE-Proton9-1\n'
mkproton "${ROOT}/src/Named Game/runners/GE-Proton9-1" GE-Proton9-1
mkjoint "Wine Joint Game" 'WINE=mine\n'
mkwine "${ROOT}/src/Wine Joint Game/runners/wine-mine"
mkjoint "Missing Runner Game" 'PROTON=Absent-Proton\n'
mkjoint "Relative Runner Game" 'RUNNER=runner/files/bin/wine\n'
mkjoint "Two Runners Game" ""
mkproton "${ROOT}/src/Two Runners Game/runners/A-Proton" A-Proton
mkproton "${ROOT}/src/Two Runners Game/runners/B-Proton" B-Proton

# Faux sysfs hidraw : une DualSense Bluetooth dont le nœud est illisible
mkdir -p "${ROOT}/sysfs/hidraw99/device"
echo "HID_ID=0005:0000054C:00000CE6" > "${ROOT}/sysfs/hidraw99/device/uevent"

# ── Outils de scénario ─────────────────────────────────────────────────

# Rend la trace indépendante de la machine : chemins, tailles (du),
# horodatage des archives, environnement (Docker ou non), emplacement des
# outils système (--doctor).
normalize() {
    # Barres de progression (mksquashfs, unsquashfs) : leur sortie dépend de la
    # version des outils et du terminal (\r) ; elles ne sont pas comparées.
    sed -e 's/\r//g' -e '/^\[=*|\] [0-9]*\/[0-9]* 100%$/d' \
        -e "s#${ROOT}#ROOT#g" -e "s#${LAUNCHER}#LAUNCHER#g" -e "s#${SYNC_HOST}#HOTE#g" \
        -e 's/-[0-9]\{8\}-[0-9]\{6\}\(-[0-9]*\)\{0,1\}\.tar\./-DATE.tar./g' \
        -e 's/^Version : [0-9a-f]\{12\}$/Version : BUILD/' \
        -e 's#^\(  ✓ [a-z0-9-]*\) (\(/\|ROOT/sysbin/\)[^)]*)#\1 (PATH)#' \
        -e 's/^\(Environnement *: \).*/\1ENV/' \
        -e 's/ \{1,\}[0-9][0-9.,]*[KMGT] │/ SIZE │/g' \
        -e 's# \{1,\}0 │ ROOT/# SIZE │ ROOT/#' \
        -e 's/^\(Taille *: \).*/\1SIZE/' \
        -e 's/associée le [0-9-]* [0-9:]*)/associée le DATE)/' \
        -e 's/^Machines associées ([0-9]*)$/Machines associées (N)/' \
        -e 's/ (\([0-9][0-9.,]*[KMGT]\{0,1\}\))$/ (SIZE)/' \
        -e 's/gardé [0-9][0-9.,]*[KMGT]\{0,1\} /gardé SIZE /' \
        -e 's/^\(Parallel unsquashfs: Using \)[0-9]* /\1N /' \
        -e 's/ [0-9][0-9.,]*[KMGT]\{0,1\} \{1,\}ROOT\// SIZE         ROOT\//' \
        -e 's/(\([0-9][0-9.,]*[KMGT]\{0,1\}\) au total)/(SIZE au total)/'
}

# step <titre> <commande...> : exécute, puis journalise sorties, code de
# retour et appels au faux Wine.
step() {
    local title="$1" rc
    shift
    : > "$FAKELOG"
    ( cd "$ROOT" && "$@" ) < /dev/null > "${ROOT}/stdout" 2> "${ROOT}/stderr"
    rc=$?
    {
        echo "################ $title"
        normalize < "${ROOT}/stdout"
        if [[ -s "${ROOT}/stderr" ]]; then
            echo "-- stderr"
            normalize < "${ROOT}/stderr"
        fi
        echo "== rc=$rc"
        normalize < "$FAKELOG"
    } >> "$OUT"
}

# snapshot <titre> : arborescence des sauvegardes et du cache, liens compris.
# Écarté : .wh..opq, périphérique que les anciens fuse-overlayfs (1.13, Ubuntu 24.04)
# ajoutent à côté du marqueur .wh..wh..opq ; la trace ne dépend pas de leur version.
snapshot() {
    {
        echo "################ TREE $1"
        ( cd "$ROOT" && find saves cache userdata src -printf '%y %p -> %l\n' 2>/dev/null \
            | grep -v '/work/\|/\.work/\|/\.wh\.\.opq ' | sort ) | normalize
    } >> "$OUT"
}

# note <texte> : ligne libre dans la trace (état observé).
note() {
    echo "## $*" >> "$OUT"
}

# names_in <dossier> : noms visibles du dossier, un par ligne, triés comme ls
# (glob plutôt que ls, SC2012) ; rien si le dossier est absent ou vide.
names_in() {
    local f
    for f in "$1"/*; do
        [[ -e "$f" || -L "$f" ]] && printf '%s\n' "${f##*/}"
    done
    return 0
}

# existing_rel <chemin...> : chemins existants, relatifs à $ROOT, triés comme
# ls -d et séparés par des espaces (remplace ls -d … | sed "s|$ROOT/||").
existing_rel() {
    local p
    for p in "$@"; do
        [[ -e "$p" ]] && printf '%s\n' "${p#"$ROOT"/}"
    done | sort | paste -sd ' '
}

mounted() {
    if mountpoint -q "$1"; then echo "monté"; else echo "non monté"; fi
}

# lock_state <clé> : un verrou absent est signalé ; flock le créerait et le dirait
# « libre », et un mauvais nom passerait sans rien vérifier.
lock_state() {
    if [[ ! -e "${ROOT}/cache/locks/${1}.lock" ]]; then
        echo "ABSENT"
    elif flock -n "${ROOT}/cache/locks/${1}.lock" true; then echo "libre"; else echo "tenu"; fi
}

# background <commande...> : processus de fond, arrêté par stop_background.
background() {
    "$@" &
    BG_PIDS+=($!)
    sleep 0.3
}

stop_background() {
    local pid
    for pid in "${BG_PIDS[@]}"; do kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; done
    BG_PIDS=()
}

# ── Scénarios ──────────────────────────────────────────────────────────

L="$LAUNCHER"
: > "$OUT"

# Saves, copies de travail et verrous sont rangés par clé, pas par nom d'image : le
# nom technique (roms/win/Solo Game → sologame), précédé du système hors de roms/win
# (roms/layers/Layer Game → layerslayergame). Écrites en dur ici : si la règle change,
# la trace le dit.

# shellcheck disable=SC2016

# Ligne de commande
step help          "$L" --help
step doctor        env HIDRAW_SYSFS="$ROOT/sysfs" "$L" --doctor
step doctor-amd    env WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" WSQUASHFS_VK_ICD_DIR="$ROOT/icd" WSQUASHFS_FSR4_DIR="$ROOT/fsr4" "$L" --doctor
step doctor-nvidia env WSQUASHFS_DRM_SYSFS="$ROOT/drm-nvidia" "$L" --doctor
step doctor-both   env WSQUASHFS_DRM_SYSFS="$ROOT/drm-both" "$L" --doctor
note "doctor json avec CLICOLOR_FORCE=1 : $(CLICOLOR_FORCE=1 "$L" --doctor json 2>&1 | grep -c $'\x1b') code(s) de couleur"
step list-empty    "$L" --list
step backup-removed "$L" --backup
step noarg         "$L"
step badopt        "$L" --nope
step badext        "$L" "$ROOT/src/Solo Game/autorun.cmd"
step two-games     "$L" a.wsquashfs b.wsquashfs
step wine-noarg    "$L" --wine
step exec-usage    "$L" --exec "$ROMS/x.wsquashfs"

# --pack / --info
step pack1         "$L" --pack "$P" "$ROMS/Arcade Game.wsquashfs"
note "options de --pack : $(unsquashfs -s "$ROMS/Arcade Game.wsquashfs" | grep -E '^(Compression|Block size)' | paste -sd ' ')"
step pack-exist    "$L" --pack "$P" "$ROMS/Arcade Game.wsquashfs"
step pack2         "$L" --pack "$S" "$ROMS/Solo Game.wsquashfs"
step pack3         "$L" --pack "$W"
mv "${ROOT}/src/Old32.wsquashfs" "$ROMS/"
step pack4         "$L" --pack "$X" "$ROMS/Proton Game.wsquashfs"
step pack-usage    "$L" --pack
step info1         "$L" --info "$ROMS/Arcade Game.wsquashfs"
step info2         "$L" --info "$ROMS/Solo Game.wsquashfs"
step info3         "$L" --info "$X"
step info-usage    "$L" --info

# Lancement d'un prefix Batocera (overlay)
step run-arcade    env WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
snapshot after-arcade
note "verrou Arcade Game après la partie : $(lock_state "arcadegame")"
step run-arcade2   env WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
printf 'CMD=Config.exe\nDXVK=\nGAME_VERSION="9.9"\n' > "$ROMS/Arcade Game.wsquashfs.autorun"
step run-override  env WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
step info-override "$L" --info "$ROMS/Arcade Game.wsquashfs"
rm "$ROMS/Arcade Game.wsquashfs.autorun"
step exec-tool     env WSQUASHFS_UMU=0 "$L" --exec "$ROMS/Arcade Game.wsquashfs" winecfg
step exec-rel      env WSQUASHFS_UMU=0 "$L" --exec "$ROMS/Arcade Game.wsquashfs" config.exe /x
step wine-missing  env WSQUASHFS_UMU=0 "$L" --wine nonexistent "$ROMS/Arcade Game.wsquashfs"
step wine-proton   env WSQUASHFS_UMU=0 "$L" --wine GE-Proton9 "$ROMS/Arcade Game.wsquashfs"

# Jeu seul, prefix Proton, umu
step solo-noumu    env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
snapshot after-solo
step solo-again    env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"

# Dossier .pc : essayé en overlay comme son image, jamais modifié ; ses
# sauvegardes sont celles de « Folder Game » (nom de l'image à venir).
cp -a "$S" "$ROMS/Folder Game.pc"
before=$(cd "$ROMS/Folder Game.pc" && find . -printf '%p %s\n' | sort | md5sum)
step folder-pc     env WSQUASHFS_UMU=0 "$L" "$ROMS/Folder Game.pc"
note "dossier .pc après le lancement : $([[ "$(cd "$ROMS/Folder Game.pc" && find . -printf '%p %s\n' | sort | md5sum)" == "$before" ]] && echo inchangé || echo MODIFIÉ)"
note "sauvegardes : $(existing_rel "$ROOT/saves/foldergame")"
step folder-pc-mount "$L" --mount "$ROMS/Folder Game.pc"
note "Folder Game pendant --mount : $(mounted "${ROOT}/cache/wine/foldergame")"
step folder-pc-umount "$L" --umount "$ROMS/Folder Game.pc"
step folder-pc-show "$L" --show "$ROMS/Folder Game.pc"
step folder-pc-pack "$L" --pack "$ROMS/Folder Game.pc"
note "image du dossier .pc : $(names_in "$ROMS" | grep '^Folder Game' | paste -sd ' ')"
rm -f "$ROMS/Folder Game.wsquashfs"
rm -rf "$ROMS/Folder Game.pc" "$ROOT/saves/foldergame" "$ROOT/saves/.images/foldergame" "$ROOT/saves/.games/foldergame.json" \
       "$ROOT/cache/mnt/foldergame" "$ROOT/cache/wine/foldergame" "$ROOT/cache/locks/foldergame.lock"
# Dossier brut sans autorun.cmd : lancé comme un .pc (overlay, mêmes
# sauvegardes) ; exécutable détecté, désinstalleur et redistribuable écartés.
RG="$ROMS/Raw Game"
mkdir -p "$RG/game" "$RG/_CommonRedist"
printf 'MZ' > "$RG/game/RawGame.exe"
printf 'MZ' > "$RG/unins000.exe"
printf 'MZ' > "$RG/_CommonRedist/vcredist_x64.exe"
before=$(cd "$RG" && find . -printf '%p %s\n' | sort | md5sum)
step raw-one       env WSQUASHFS_UMU=0 "$L" "$RG"
note "dossier brut après le lancement : $([[ "$(cd "$RG" && find . -printf '%p %s\n' | sort | md5sum)" == "$before" ]] && echo inchangé || echo MODIFIÉ)"
note "sauvegardes : $(existing_rel "$ROOT/saves/rawgame" "$ROOT/saves/.images/rawgame")"
note "mémo sans doute : $([[ -e "$RG.autorun" ]] && echo écrit || echo absent)"
# Deux candidats : doute, mémo écrit à côté (le plus proche du nom), puis relu.
printf 'MZ' > "$RG/game/other.exe"
step raw-doubt     env WSQUASHFS_UMU=0 "$L" "$RG"
note "mémo : $(grep -a '^\(CMD\|DIR\)=' "$RG.autorun" 2>/dev/null | tr -d '\r' | paste -sd ' ')"
step raw-memo      env WSQUASHFS_UMU=0 "$L" "$RG"
rm -rf "$RG" "$RG.autorun" "$ROOT/saves/rawgame" "$ROOT/saves/.images/rawgame" "$ROOT/saves/.games/rawgame.json" \
       "$ROOT/cache/mnt/rawgame" "$ROOT/cache/wine/rawgame" "$ROOT/cache/locks/rawgame.lock"
# Dossier brut sans aucun exécutable : arrêt avec l'indication --set CMD=.
mkdir -p "$RG" && printf 'MZ' > "$RG/unins000.exe"
step raw-none      env WSQUASHFS_UMU=0 "$L" "$RG"
rm -rf "$RG" "$ROOT/saves/rawgame" "$ROOT/saves/.images/rawgame" "$ROOT/saves/.games/rawgame.json" \
       "$ROOT/cache/mnt/rawgame" "$ROOT/cache/wine/rawgame" "$ROOT/cache/locks/rawgame.lock"
step proton-umu    "$L" "$ROMS/Proton Game.wsquashfs"
step proton-nodxvk env WSQUASHFS_DXVK_DIR=/nope "$L" "$ROMS/Proton Game.wsquashfs"
step win32-hidraw  env WSQUASHFS_UMU=0 HIDRAW_SYSFS="$ROOT/sysfs" "$L" "$ROMS/Old32.wsquashfs"

# GPU : AMD (FSR par autorun via WSQUASHFS_FSR), NVIDIA (pas de réglage AMD)
step gpu-amd-fsr  env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" WSQUASHFS_FSR=1 "$L" "$ROMS/Solo Game.wsquashfs"
step gpu-amd      env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" "$L" "$ROMS/Solo Game.wsquashfs"
step gpu-nvidia   env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-nvidia" "$L" "$ROMS/Solo Game.wsquashfs"
step gpu-amd-fsr4 env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" WSQUASHFS_FSR4=1 WSQUASHFS_FSR4_DIR="$ROOT/fsr4" "$L" "$ROMS/Solo Game.wsquashfs"
snapshot after-fsr4
step gpu-amd-fsr4-nodll env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" WSQUASHFS_FSR4=1 WSQUASHFS_FSR4_DIR="$ROOT/no-fsr4" "$L" "$ROMS/Solo Game.wsquashfs"
snapshot after-fsr4-off
step gpu-nvidia-fsr4 env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-nvidia" WSQUASHFS_FSR4=1 WSQUASHFS_FSR4_DIR="$ROOT/fsr4" "$L" "$ROMS/Solo Game.wsquashfs"
# FSR4 fournie par le système (/usr/share/fsr4), sans WSQUASHFS_FSR4_DIR.
# Lien et DLL retirés ensuite : les scénarios suivants n'en dépendent pas.
mkdir -p "$WSQUASHFS_SYSROOT/usr/share/fsr4"
cp "$ROOT/fsr4/amdxcffx64.dll" "$WSQUASHFS_SYSROOT/usr/share/fsr4/"
step gpu-amd-fsr4-system env WSQUASHFS_UMU=0 WSQUASHFS_DRM_SYSFS="$ROOT/drm-amd" WSQUASHFS_FSR4=1 "$L" "$ROMS/Solo Game.wsquashfs"
note "lien FSR4 -> $(readlink "$ROOT/saves/sologame/pfx/drive_c/windows/system32/amdxcffx64.dll" | normalize)"
rm -f "$ROOT/saves/sologame/pfx/drive_c/windows/system32/amdxcffx64.dll"
rm -rf "$WSQUASHFS_SYSROOT/usr/share/fsr4"

# PRE= (avant le jeu) et ATTACH= (pendant le jeu, GAME_PID = PID de hook.exe)
step pack-hook     "$L" --pack "$H" "$ROMS/Hook Game.wsquashfs"
step pack-prefail  "$L" --pack "$F" "$ROMS/Pre Fail Game.wsquashfs"
step hook-run      env WSQUASHFS_UMU=0 FAKE_SLEEP=1 FAKE_COMM=hook.exe "$L" "$ROMS/Hook Game.wsquashfs"
snapshot after-hook
step hook-prefail  env WSQUASHFS_UMU=0 FAKE_SLEEP=1 FAKE_COMM=hook.exe "$L" "$ROMS/Pre Fail Game.wsquashfs"
# Un hook.exe hors du prefix du jeu (autre jeu ouvert) n'est pas retenu
mkdir -p "${ROOT}/decoy"
ln -sf "$(command -v sleep)" "${ROOT}/decoy/hook.exe"
"${ROOT}/decoy/hook.exe" 60 &
BG_PIDS+=($!)
step hook-noproc   env WSQUASHFS_UMU=0 "$L" "$ROMS/Hook Game.wsquashfs"
kill "${BG_PIDS[-1]}" 2>/dev/null
# --exec : ni PRE ni ATTACH
step hook-exec     env WSQUASHFS_UMU=0 "$L" --exec "$ROMS/Hook Game.wsquashfs" hook.exe
step pack-loader   "$L" --pack "$LG" "$ROMS/Loader Game.wsquashfs"
step hook-loader   env WSQUASHFS_UMU=0 FAKE_SLEEP=1 FAKE_COMM=hook.exe FAKE_DETACH=1 "$L" "$ROMS/Loader Game.wsquashfs"
note "processus laissés par ATTACH : $(pgrep -fc '^wsq-attach-child')"

# Runner joint à l'image : pris dans l'image en lecture seule (cache/mnt),
# avant les runners de la machine ; --wine reste prioritaire ; introuvable :
# erreur.
for g in "Joint Game" "Named Game" "Wine Joint Game" "Missing Runner Game" \
         "Relative Runner Game" "Two Runners Game"; do
    step "pack-${g// /-}" "$L" --pack "${ROOT}/src/$g" "$ROMS/$g.wsquashfs"
done
step info-joint    "$L" --info "$ROMS/Joint Game.wsquashfs"
step info-named    "$L" --info "$ROMS/Named Game.wsquashfs"
step info-two      "$L" --info "$ROMS/Two Runners Game.wsquashfs"
step joint-auto    "$L" "$ROMS/Joint Game.wsquashfs"
step joint-named   "$L" "$ROMS/Named Game.wsquashfs"
step joint-option  env WSQUASHFS_UMU=0 "$L" --wine tkg-fake "$ROMS/Named Game.wsquashfs"
step joint-wine    env WSQUASHFS_UMU=0 "$L" "$ROMS/Wine Joint Game.wsquashfs"
step joint-missing "$L" "$ROMS/Missing Runner Game.wsquashfs"
step joint-relative "$L" "$ROMS/Relative Runner Game.wsquashfs"
step joint-missing-option env WSQUASHFS_UMU=0 "$L" --wine tkg-fake "$ROMS/Missing Runner Game.wsquashfs"
step joint-relative-option env WSQUASHFS_UMU=0 "$L" --wine tkg-fake "$ROMS/Relative Runner Game.wsquashfs"
step joint-two     env WSQUASHFS_UMU=0 "$L" "$ROMS/Two Runners Game.wsquashfs"
step joint-copy    env FAIL_OVERLAY=1 "$L" "$ROMS/Joint Game.wsquashfs"

# --mount / --umount : les démons FUSE ne doivent pas garder le verrou
step mount         "$L" --mount "$ROMS/Solo Game.wsquashfs"
note "verrou Solo Game pendant --mount : $(lock_state "sologame")"
step list-mounted  "$L" --list
step mount-run     env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
step umount        "$L" --umount "$ROMS/Solo Game.wsquashfs"

# Jeu installé (--install)
step install       "$L" --install "$ROMS/Arcade Game.wsquashfs" "$ROOT/installed"
step install-exist "$L" --install "$ROMS/Arcade Game.wsquashfs" "$ROOT/installed"
step run-dir       env WSQUASHFS_UMU=0 "$L" "$ROOT/installed/Arcade Game"
step mount-dir     "$L" --mount "$ROOT/installed/Arcade Game"

# --clean ne garde que les 3 dernières archives de --erase par jeu et retire
# les archives inachevées (.part) ; les autres fichiers du dossier restent.
BACKUPS="$HOME/.local/share/wsquashfs/backups"
mkdir -p "$BACKUPS"
for f in "Jeu-A-20261101-100000.tar.zst" "Jeu-A-20261101-100000-2.tar.zst" "Jeu-A-20261102-100000.tar.zst" \
         "Jeu-A-20261103-100000.tar.zst" "Autre-20261001-090000.tar.gz" \
         "Jeu-A-20261104-100000.tar.zst.part" "notes.txt"; do
    printf 'x' > "${BACKUPS}/${f}"
done

# --clean / --clear
snapshot before-clean
step clean         "$L" --clean
snapshot after-clean
# Noms réels (non normalisés) : c'est le choix des archives gardées qui compte.
echo "## archives après --clean : $(names_in "$BACKUPS" | paste -sd ' ')" >> "$OUT"
rm -rf "$BACKUPS"
step clear-one     "$L" --clear "Solo Game"
step clear-none    "$L" --clear "Unknown"
# Argument vide (variable non définie) : refusé, il désignait le dossier de toutes les sauvegardes.
step clear-empty   "$L" --clear ""
step clear-all     "$L" --clear
snapshot after-clear
note "archives après --clear : $(names_in "$BACKUPS" | wc -l)"
step list-after-clear "$L" --list
step umount-all    "$L" --umount

# Mode copy (overlay en échec), puis cache valide
step copy1         env FAIL_OVERLAY=1 WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
snapshot after-copy
step copy2         env FAIL_OVERLAY=1 WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
# Mode copy : les sauvegardes de partie (drive_c/users de la copie) survivent
# à --clean, puis à une image modifiée (copie refaite).
mkdir -p "$ROOT/cache/wine/arcadegame/drive_c/users/steamuser/Documents"
echo partie > "$ROOT/cache/wine/arcadegame/drive_c/users/steamuser/Documents/slot1.sav"
step copy-clean    "$L" --clean
snapshot after-copy-clean
step copy3         env FAIL_OVERLAY=1 WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
note "sauvegarde après --clean puis relance : $(cat "$ROOT/cache/wine/arcadegame/drive_c/users/steamuser/Documents/slot1.sav" 2>&1)"
touch -d '2030-01-01' "$ROMS/Arcade Game.wsquashfs"
step copy4         env FAIL_OVERLAY=1 WSQUASHFS_UMU=0 "$L" "$ROMS/Arcade Game.wsquashfs"
note "sauvegarde après changement d'image : $(cat "$ROOT/cache/wine/arcadegame/drive_c/users/steamuser/Documents/slot1.sav" 2>&1)"
note "mises de côté restantes : $(names_in "$ROOT/cache/copy-users" | wc -l)"

# Jeu en cours, reconnu par son WINEPREFIX : chemin par défaut
# (…/wsquashfs/wine) et chemin du CACHE_DIR personnalisé.
background env "WINEPREFIX=/x/wsquashfs/wine/old32" sleep 30
step in-use-default env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
stop_background
step mount-old32   "$L" --mount "$ROMS/Old32.wsquashfs"
background env "WINEPREFIX=${ROOT}/cache/wine/old32/pfx" sleep 30
step in-use-cache  env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
step list-running  "$L" --list
step other-game    env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
note "Old32 (en cours) après le lancement d'un autre jeu : $(mounted "${ROOT}/cache/wine/old32")"
step clean-running "$L" --clean
note "Old32 (en cours) après --clean : $(mounted "${ROOT}/cache/wine/old32")"
stop_background

# Verrou tenu par un autre lancement (Wine pas encore démarré)
background flock -o "${ROOT}/cache/locks/old32.lock" sleep 30
step locked        env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
step list-locked   "$L" --list
step locked-other  env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
note "Old32 (verrouillé) après le lancement d'un autre jeu : $(mounted "${ROOT}/cache/wine/old32")"
step clean-locked  "$L" --clean
note "Old32 (verrouillé) après --clean : $(mounted "${ROOT}/cache/wine/old32")"
step clean-one-locked "$L" --clean "$ROMS/Old32.wsquashfs"
note "Old32 (verrouillé) après --clean Old32 : $(mounted "${ROOT}/cache/wine/old32")"
stop_background
step unlocked      env WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
note "Old32 (libéré) après le lancement d'un autre jeu : $(mounted "${ROOT}/cache/wine/old32")"

# Runner imposé par l'autorun (fichier de surcharge)
O="$ROMS/Old32.wsquashfs.autorun"
printf 'RUNNER=/nope/wine\n' > "$O"
step runner-bad    env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'RUNNER=%s\n' "$TKG/bin/wine" > "$O"
step runner-ok     env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'WINE=foo\n' > "$O"
step wine-foo      env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'WINE=tkg-fake\n' > "$O"
step wine-tkg      env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'WINE=system\n' > "$O"
step wine-system   env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'PROTON=GE-Proton9-1\n' > "$O"
step proton-on-wine "$L" "$ROMS/Old32.wsquashfs"
printf 'CMD=\n' > "$O"
step no-cmd        env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'CMD=start.bat -path "C:\\Mon Jeu\\x" -n "" fin\n' > "$O"
step cmd-quotes    env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'CMD=missing.exe\n' > "$O"
step no-exe        env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
printf 'SAVEDIR=\nSAVEFILES=drive_c\\game\\a.sav;drive_c/game/b.sav\nHIDRAW=bt\nFSYNC=1\nVKD3D=0\nD7VK=0\n' > "$O"
step savefiles     env WSQUASHFS_UMU=0 WSQUASHFS_HIDRAW=0 "$L" "$ROMS/Old32.wsquashfs"
snapshot after-savefiles
rm -f "$O"
step proton-option "$L" --wine GE-Proton9-1 "$ROMS/Solo Game.wsquashfs"
step solo-umu      "$L" "$ROMS/Solo Game.wsquashfs"

# PROTON_DEFAULT (réglages machine, 28/12) : famille choisie, puis famille absente ; un jeu qui
# impose son Wine n'est pas touché. Prefix Wine de Solo Game mis de côté : Proton en crée un neuf.
mv "$ROOT/saves/sologame" "$ROOT/sologame.bak"
CACHY="$HOME/.local/share/Steam/compatibilitytools.d/proton-cachyos-11.0-1-slr"
mkproton "$CACHY" cachyos-11.0-1-slr
mkdir -p "$HOME/.config/wsquashfs"
printf 'PROTON_DEFAULT=proton-cachyos\n' > "$HOME/.config/wsquashfs/defaults.autorun"
step proton-default "$L" "$ROMS/Solo Game.wsquashfs"
printf 'WINE=tkg-fake\n' > "$O"
step proton-default-wine env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
rm -f "$O"
printf 'PROTON_DEFAULT=UMU-Proton\n' > "$HOME/.config/wsquashfs/defaults.autorun"
step proton-default-absent "$L" "$ROMS/Solo Game.wsquashfs"
rm -rf "$HOME/.config/wsquashfs/defaults.autorun" "$CACHY" "$ROOT/saves/sologame"
mv "$ROOT/sologame.bak" "$ROOT/saves/sologame"

# Prefix win32 avec un Wine WoW64 seul (sans i386-unix)
mv "$TKG/lib/wine/i386-unix" "${ROOT}/i386-unix.bak"
rm -rf "$ROOT/saves/old32"
step win32-nowine  env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
rm -rf "$ROOT/saves/old32"
step win32-option  env WSQUASHFS_UMU=0 "$L" --wine tkg-fake "$ROMS/Old32.wsquashfs"
# … et un Wine classique installé à côté : il lance le jeu ET reg add
mkwine "$HOME/.local/share/wsquashfs/wine/wine-classic"
rm -rf "$ROOT/saves/old32"
step win32-swap    env WSQUASHFS_UMU=0 "$L" "$ROMS/Old32.wsquashfs"
rm -rf "$HOME/.local/share/wsquashfs/wine/wine-classic"
mv "${ROOT}/i386-unix.bak" "$TKG/lib/wine/i386-unix"

# --clean avec un vrai doublon (copie identique d'un fichier de l'image)
mkdir -p "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin"
cp "$P/drive_c/Game Dir/Bin/Config.exe" "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin/Config.exe"
echo modified > "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin/Game.EXE"
step clean-dup     "$L" --clean
snapshot after-clean-dup

# --clean <jeu> : ce jeu seul. Archives en trop et copie de travail d'un autre jeu : gardées.
cp "$P/drive_c/Game Dir/Bin/Config.exe" "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin/Config.exe"
mkdir -p "$BACKUPS" "$ROOT/cache/wine/arcadegame" "$ROOT/cache/wine/temoin"
for d in 01 02 03 04; do printf 'x' > "${BACKUPS}/Jeu-A-202611${d}-100000.tar.zst"; done
for a in "Unknown" "" "/" "--force"; do step "clean-refused '$a'" "$L" --clean "$a"; done
step clean-two     "$L" --clean "Arcade Game" "Solo Game"
note "avant --clean <jeu> : $(names_in "$ROOT/cache/wine" | paste -sd ' '), Config.exe $(names_in "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin" | grep -c Config)"
step clean-one     "$L" --clean "$ROMS/Arcade Game.wsquashfs"
note "après --clean <jeu> : $(names_in "$ROOT/cache/wine" | paste -sd ' '), Config.exe $(names_in "$ROOT/saves/arcadegame/pfx/drive_c/Game Dir/Bin" | grep -c Config)"
echo "## archives après --clean <jeu> : $(names_in "$BACKUPS" | paste -sd ' ')" >> "$OUT"
rm -rf "$BACKUPS" "$ROOT/cache/wine/temoin"

step umount-final  "$L" --umount
note "montages restants : $(mount | grep -cF "$ROOT")"

# ── Réglages par couches (06/11) ───────────────────────────────────────
# machine (fichier, puis WSQUASHFS_*) → dossier → image → surcharge → --set,
# ENV= fusionné variable par variable. Jeu à part, dans son propre dossier
# de roms : le .defaults.autorun du dossier ne touche aucun autre jeu.
LR="${ROOT}/userdata/roms/layers"
mkdir -p "$LR"
mkjoint "Layer Game" 'DXVK=1\nENV=FOO=img BAR=img\n'
step layers-pack   "$L" --pack "${ROOT}/src/Layer Game" "$LR/Layer Game.wsquashfs"
step layers-show   "$L" --show "$LR/Layer Game.wsquashfs"
printf 'DXVK=0\nNVAPI=0\nENV=ZED=dir\n' > "$LR/.defaults.autorun"
printf 'ENV=BAR=over -FOO\r\n' > "$LR/Layer Game.wsquashfs.autorun"
step layers-show-all "$L" --show "$LR/Layer Game.wsquashfs" --set NVAPI=1
step layers-run    env WSQUASHFS_UMU=0 "$L" "$LR/Layer Game.wsquashfs"
mkdir -p "$HOME/.config/wsquashfs"
printf 'VKD3D=0\nD7VK=0\nVIRTUAL_DESKTOP=800x600\n' > "$HOME/.config/wsquashfs/defaults.autorun"
step layers-machine env WSQUASHFS_D7VK=1 "$L" --show "$LR/Layer Game.wsquashfs"
step layers-set    env WSQUASHFS_UMU=0 "$L" --set ENV=FOO=set --set VIRTUAL_DESKTOP= "$LR/Layer Game.wsquashfs"
printf 'ENV=\nDXVK=\n' > "$LR/Layer Game.wsquashfs.autorun"
step layers-env-empty env WSQUASHFS_UMU=0 "$L" "$LR/Layer Game.wsquashfs"
step layers-show-empty "$L" --show "$LR/Layer Game.wsquashfs"
step set-bad       "$L" --set nope "$LR/Layer Game.wsquashfs"
step show-usage    "$L" --show
rm -f "$HOME/.config/wsquashfs/defaults.autorun" "$LR/.defaults.autorun" "$LR/Layer Game.wsquashfs.autorun"

# --prepare : prefix préparé, jeu non lancé
step prepare       env WSQUASHFS_UMU=0 "$L" --prepare "$LR/Layer Game.wsquashfs"
note "Layer Game après --prepare : $(mounted "${ROOT}/cache/wine/layerslayergame")"

# --headless : jeu dans gamescope (faux gamescope qui journalise)
mkdir -p "$ROOT/gs"
cat > "$ROOT/gs/gamescope" <<'EOF'
#!/bin/bash
echo "GAMESCOPE args:$(printf ' [%s]' "$@")" >> "$FAKELOG"
while [[ $# -gt 0 && "$1" != "--" ]]; do shift; done
shift
exec "$@"
EOF
chmod +x "$ROOT/gs/gamescope"
step headless      env WSQUASHFS_UMU=0 PATH="$ROOT/gs:$PATH" "$L" --headless "$LR/Layer Game.wsquashfs"

# --save / --saves : sauvegardes de partie de l'overlay copiées dans
# userdata/saves/<système>/<jeu>, caches et fichiers supprimés exclus
U="$ROOT/saves/layerslayergame/pfx/drive_c/users/wsqtest"
mkdir -p "$U/Documents/My Game" "$U/AppData/Roaming/Studio" "$U/AppData/Local/Temp" \
         "$U/AppData/Local/NVIDIA/DXCache" "$U/AppData/Local/Studio"
echo slot1 > "$U/Documents/My Game/slot1.sav"
: > "$U/Documents/My Game/.wh.old.sav"
echo cfg > "$U/AppData/Roaming/Studio/options.ini"
echo prog > "$U/AppData/Local/Studio/progress.dat"
echo tmp > "$U/AppData/Local/Temp/junk.tmp"
echo cache > "$U/AppData/Local/NVIDIA/DXCache/x.bin"
step saves-one     "$L" --save "Layer Game.wsquashfs"
note "copie : $(cd "$ROOT/userdata/saves/layers/Layer Game" && find . -type f | sort | tr '\n' ' ')"
step saves-again   "$L" --save "Layer Game"
step saves-unknown "$L" --save "Unknown"
step saves-all     "$L" --saves
step saves-arg     "$L" --saves "Layer Game"
step umount-layers "$L" --umount
# Layer Game retiré : la trace de l'overlay noyau, plus bas, ne le voit pas.
rm -rf "$ROOT/saves/layerslayergame" "$ROOT/saves/.images/layerslayergame" "$ROOT/saves/.games/layerslayergame.json" "$ROOT/saves/.work/layerslayergame" \
       "$ROOT/cache/wine/layerslayergame" "$ROOT/cache/mnt/layerslayergame" "$ROOT/cache/locks/layerslayergame.lock" \
       "$ROOT/userdata/saves/layers" "$LR" "$ROOT/src/Layer Game" "$ROOT/gs"

# --erase : drive_c/users archivé, puis toutes les sauvegardes supprimées
mkdir -p "$ROOT/saves/arcadegame/pfx/drive_c/users/steamuser/Documents"
echo partie > "$ROOT/saves/arcadegame/pfx/drive_c/users/steamuser/Documents/slot1.sav"
step erase-one     "$L" --erase "Arcade Game"
note "contenu de l'archive : $(tar -tf "$BACKUPS"/arcadegame-*.tar.zst 2>&1 | grep -v '/$\|/\.wh\.\.opq$' | sort | paste -sd ' ')"
step erase-none    "$L" --erase "Unknown"
step erase-empty   "$L" --erase ""
note "sauvegardes après --erase \"\" : $(names_in "$ROOT/saves" | wc -l) jeux"
step erase-all     "$L" --erase
snapshot after-erase
note "archives après --erase : $(names_in "$BACKUPS" | normalize | paste -sd ' ')"

# ── Synchro entre machines (--sync) ────────────────────────────────────
#
# Deux machines simulées, chacune avec son HOME, sa configuration, ses
# sauvegardes et ses backups : B (--pair, puis --agent) et A (--sync). Le code
# wsq:// de B est lu dans la sortie de --pair, sans entrer dans la trace
# (jeton, adresse). Le nom d'hôte, celui de B comme de A, devient HOTE.
SYNC_PORT=18791
sync_raw() { # sync_raw <A|B> <commande...> : lanceur sur la machine A ou B, sans trace
    local m="$1" base
    shift
    base="$ROOT/sync$m"
    env HOME="$base/home" XDG_CONFIG_HOME="$base/config" WSQUASHFS_CACHE="$base/cache" \
        WSQUASHFS_SAVES_DIR="$base/saves" WSQUASHFS_BACKUP_DIR="$base/backups" "$L" "$@"
}
sync_step() { # sync_step <titre> <A|B> <commande...> : comme step, sur la machine A ou B
    local title="$1" m="$2"
    shift 2
    step "$title" env HOME="$ROOT/sync$m/home" XDG_CONFIG_HOME="$ROOT/sync$m/config" \
        WSQUASHFS_CACHE="$ROOT/sync$m/cache" WSQUASHFS_SAVES_DIR="$ROOT/sync$m/saves" \
        WSQUASHFS_BACKUP_DIR="$ROOT/sync$m/backups" "$L" "$@"
}
sync_files() { # sync_files <A|B> : sauvegardes de la machine, une ligne
    # (sans .sync/ : l'état y est rangé sous l'empreinte d'un certificat neuf à chaque essai)
    ( cd "$ROOT/sync$1/saves" 2>/dev/null && find . -path ./.sync -prune -o -type f -print | sort | paste -sd ' ' ) | normalize
}
mkdir -p "$ROOT/syncA/home" "$ROOT/syncB/home"

# B s'annonce : --pair affiche le code et attend l'association, en arrière-plan
# (PID gardé). Lancé directement, sans sync_raw : $! est le lanceur lui-même.
env HOME="$ROOT/syncB/home" XDG_CONFIG_HOME="$ROOT/syncB/config" WSQUASHFS_CACHE="$ROOT/syncB/cache" \
    WSQUASHFS_SAVES_DIR="$ROOT/syncB/saves" WSQUASHFS_BACKUP_DIR="$ROOT/syncB/backups" \
    "$L" --pair port "$SYNC_PORT" > "$ROOT/pair.out" 2>&1 &
PAIR_PID=$!
BG_PIDS+=("$PAIR_PID")
# Le code est wsq://JETON@HÔTE:PORT#EMPREINTE ; la note de --pair cite « wsq://… » sans @.
for _ in $(seq 100); do grep -q 'wsq://[^[:space:]]*@' "$ROOT/pair.out" && break; sleep 0.1; done
CODE=$(grep -o 'wsq://[^[:space:]]*@[^[:space:]]*' "$ROOT/pair.out" | head -1)
note "--pair sur B : code wsq:// affiché : $([[ -n "$CODE" ]] && echo oui || echo non)"

sync_step sync-pair    A --sync "$CODE"
wait "$PAIR_PID"
PAIR_RC=$?
note "--pair sur B : rc=$PAIR_RC, $(grep -o 'Associé.*' "$ROOT/pair.out" | sed -E 's/[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/ADRESSE/g' | normalize)"

# Agent de B lancé en arrière-plan (--agent), puis son état. sync-self (B --sync son
# propre code) vient après : refusé avant tout appel réseau, mais pas une association.
SYNC_AGENT_B=1
sync_raw B --agent > "$ROOT/agent.out" 2>&1
note "agent B : lancement, rc=$?"
sed -e 's/pid [0-9]*/pid N/' "$ROOT/agent.out" | normalize | sed 's/^/## /' >> "$OUT"
sync_raw B --agent status > "$ROOT/status.out" 2>&1
note "agent B : état, rc=$?"
sed -e 's/pid [0-9]*/pid N/' "$ROOT/status.out" | normalize | sed 's/^/## /' >> "$OUT"

sync_step sync-self    B --sync "$CODE"            # une machine ne s'associe pas elle-même
mkdir -p "$ROOT/syncA/saves/syncgame/pfx/drive_c/users/steamuser/Documents" "$ROOT/syncA/saves/.games"
echo '{"name": "Sync Game"}' > "$ROOT/syncA/saves/.games/syncgame.json"
echo partie-A > "$ROOT/syncA/saves/syncgame/pfx/drive_c/users/steamuser/Documents/x.sav"
sync_step sync-status  A --sync status             # rien ne change
note "A avant synchro : $(sync_files A)"
note "B avant synchro : $(sync_files B)"
sync_step sync-oneside A --sync                    # le jeu n'est que sur A : non synchronisé
note "B après --sync sans jeu : $(sync_files B)"
sync_step sync-send    A --sync "Sync Game"        # explicite : A l'envoie à B
note "B après envoi : $(sync_files B)"
sync_step sync-again   A --sync                    # rien ne change
sync_step sync-unknown A --sync "Inconnu"
# B joue de son côté : A reçoit
echo partie-B > "$ROOT/syncB/saves/syncgame/pfx/drive_c/users/steamuser/Documents/y.sav"
sync_step sync-receive A --sync "Sync Game"
note "A après réception : $(sync_files A)"
note "archives de conflit : $(names_in "$ROOT/syncA/backups" | wc -l)"
# Les deux jouent sans synchro : la version la plus LOURDE gagne, même plus ancienne. B réécrit
# y.sav en 4 Ko daté de 2026-01-01 ; A réécrit x.sav (10 octets, maintenant) : B gagne, A archive
# sa version (sur A) et reçoit celle de B. Sur B, rien n'est archivé.
yes partie-B2 | head -c 4096 > "$ROOT/syncB/saves/syncgame/pfx/drive_c/users/steamuser/Documents/y.sav"
touch -d '2026-01-01 12:00' "$ROOT/syncB/saves/syncgame/pfx/drive_c/users/steamuser/Documents/y.sav"
echo partie-A2 > "$ROOT/syncA/saves/syncgame/pfx/drive_c/users/steamuser/Documents/x.sav"
sync_step sync-conflict A --sync
note "A après conflit (B doit gagner) : y.sav = $(wc -c < "$ROOT/syncA/saves/syncgame/pfx/drive_c/users/steamuser/Documents/y.sav") octets, x.sav = $(cat "$ROOT/syncA/saves/syncgame/pfx/drive_c/users/steamuser/Documents/x.sav")"
note "archives sur A après conflit : $(names_in "$ROOT/syncA/backups" | normalize | paste -sd ' ')"
note "B après conflit : y.sav = $(wc -c < "$ROOT/syncB/saves/syncgame/pfx/drive_c/users/steamuser/Documents/y.sav") octets, x.sav = $(cat "$ROOT/syncB/saves/syncgame/pfx/drive_c/users/steamuser/Documents/x.sav")"
note "archives sur B : $(names_in "$ROOT/syncB/backups" | normalize | paste -sd ' ')"

# Premier lancement sur une machine neuve (C), B tenant lieu de manager (même protocole) : la partie
# de B est là avant le jeu. Au lancement suivant, rien n'est redemandé.
first_step() { # first_step <titre> <dossier de sauvegardes de C> <variables…>
    local title="$1" saves="$2"
    shift 2
    step "$title" env XDG_CONFIG_HOME="$ROOT/syncC/config" WSQUASHFS_SAVES_DIR="$ROOT/syncC/$saves" "$@" \
        "$L" "$ROMS/Solo Game.wsquashfs"
    note "partie de C : $(cd "$ROOT/syncC/$saves" && find . -name solo.sav -print -exec cat {} + | paste -sd ' ')"
}
SOLO_KEY=sologame
mkdir -p "$ROOT/syncC" "$ROOT/syncB/saves/$SOLO_KEY/pfx/drive_c/users/steamuser/Documents"
cp -r "$ROOT/syncA/config" "$ROOT/syncC/config"
sed -i -E 's/^( *)"url":/\1"manager": true,\n&/; 0,/\{/s//{\n  "auto": true,/' "$ROOT/syncC/config/wsquashfs/sync.json"
echo partie-de-B > "$ROOT/syncB/saves/$SOLO_KEY/pfx/drive_c/users/steamuser/Documents/solo.sav"
first_step first-launch-wine  saves  WSQUASHFS_UMU=0
first_step first-launch-again saves  WSQUASHFS_UMU=0
first_step first-launch-umu   saves-umu

sync_step sync-forget  A --sync forget "$SYNC_NAME"
sync_step sync-none    A --sync

# Arrêt de l'agent de B : le port se ferme
sync_raw B --agent stop > "$ROOT/stop.out" 2>&1
rc=$?
unset SYNC_AGENT_B
note "agent B arrêté : rc=$rc, $(sed -e 's/(pid [0-9]*)/(pid N)/' "$ROOT/stop.out" | normalize)"
if (exec 3<>"/dev/tcp/127.0.0.1/$SYNC_PORT") 2>/dev/null; then port=ouvert; else port=fermé; fi
note "port de B après arrêt : $port"

# ── Overlay noyau (namespace utilisateur) ──────────────────────────────
#
# Trace à part (expected-kernel.out), produite seulement là où la MACHINE
# peut monter un overlay noyau : la trace principale ne dépend pas de la
# machine.
# Décidé sans le code du lanceur (01/11) : avec son propre essai, une
# régression qui cassait l'overlay noyau faisait aussi ignorer ces
# scénarios, sans échec (redirect_dir=off refusé par Linux 6.18).

# Cause pour laquelle la machine ne peut pas monter d'overlay noyau en
# namespace utilisateur (essai réel sur le système de fichiers des
# sauvegardes), rien si elle le peut.
kernel_skip_reason() {
    local t tmp
    for t in unshare setpriv; do
        command -v "$t" &>/dev/null || { echo "${t} absent"; return; }
    done
    tmp=$(mktemp -d "${ROOT}/kernel-probe.XXXXXX")
    # shellcheck disable=SC2016  # développé par le shell du namespace
    unshare --user --map-current-user --mount --keep-caps -- sh -c \
        'cd "$1" && mkdir l u w m && mount -t overlay overlay -o lowerdir=l,upperdir=u,workdir=w,userxattr m' \
        _ "$tmp" &>/dev/null || echo "overlay noyau impossible en namespace utilisateur"
    chmod -R u+rwx "$tmp"
    rm -rf "$tmp"
}

EXPECTED_KERNEL="${TESTS_DIR}/expected-kernel.out"
OUT_MAIN="$OUT"
KERNEL_SKIP=$(kernel_skip_reason)
if [[ -z "$KERNEL_SKIP" ]]; then
    OUT="${ROOT}/actual-kernel.out"
    : > "$OUT"
    A="$ROOT/saves/arcadegame/pfx"
    LS_ARCADE="drive_c/Game+Dir/Bin regs"

    # Conversion des marqueurs de fuse-overlayfs : dossiers opaques (fichier
    # .wh..wh..opq, attribut user.fuseoverlayfs.opaque, noms échappés par
    # getfattr) et fichiers supprimés (.wh.<nom>).
    # shellcheck disable=SC2016

    # Sauvegardes au format fuse-overlayfs, vues par le jeu : Bin opaque
    # (fichier .wh..wh..opq : Config.exe de l'image masqué), regs opaque
    # (attribut : a.reg masqué).
    mkdir -p "$A/drive_c/Game Dir/Bin" "$A/regs"
    : > "$A/drive_c/Game Dir/Bin/.wh..wh..opq"
    echo modified > "$A/drive_c/Game Dir/Bin/Game.EXE"
    setfattr -n user.fuseoverlayfs.opaque -v y "$A/regs"
    printf 'REGEDIT4\n' > "$A/regs/b.reg"
    step kernel-arcade env WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0 FAKE_LS="$LS_ARCADE" \
        "$L" "$ROMS/Arcade Game.wsquashfs"
    snapshot after-kernel
    note "opaques : Bin=$(getfattr --only-values -n user.overlay.opaque "$A/drive_c/Game Dir/Bin" 2>/dev/null) regs=$(getfattr --only-values -n user.overlay.opaque "$A/regs" 2>/dev/null)"
    note "serveurs d'image restants : $(pgrep -cf "serve-image.*${ROOT}")"
    note "verrou Arcade Game après la partie : $(lock_state "arcadegame")"
    # Repli : fuse-overlayfs relit les sauvegardes écrites par le noyau.
    step fuse-after-kernel env WSQUASHFS_UMU=0 FAKE_LS="$LS_ARCADE" \
        "$L" "$ROMS/Arcade Game.wsquashfs"

    # Namespace refusé (conteneur sans seccomp ouvert...) : repli, ou erreur
    # si l'overlay noyau est imposé.
    mkdir -p "$ROOT/nons"
    # shellcheck disable=SC2016  # $1 du faux unshare, pas à développer ici
    printf '#!/bin/bash\n[[ "$1" == --help ]] && exec %s --help\necho "unshare: unshare failed: Operation not permitted" >&2\nexit 1\n' \
        "$(command -v unshare)" > "$ROOT/nons/unshare"
    chmod +x "$ROOT/nons/unshare"
    # Premier lancement dans le namespace : la partie de B arrive avant le jeu.
    sync_raw B --agent > /dev/null 2>&1
    SYNC_AGENT_B=1
    first_step kernel-first-launch saves-kernel WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0
    sync_raw B --agent stop > /dev/null 2>&1
    unset SYNC_AGENT_B

    step kernel-refused env WSQUASHFS_OVERLAY=auto WSQUASHFS_UMU=0 PATH="$ROOT/nons:$PATH" \
        "$L" "$ROMS/Solo Game.wsquashfs"
    step kernel-forced env WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0 PATH="$ROOT/nons:$PATH" \
        "$L" "$ROMS/Solo Game.wsquashfs"

    # Montage noyau interrompu (work/ en mode 000 laissé dans le workdir) :
    # repli sur fuse-overlayfs, pas en mode copie. Seul le montage du jeu
    # (workdir=work) échoue, pas l'essai à vide.
    mkdir -p "$ROOT/brokenov"
    cat > "$ROOT/brokenov/mount" <<EOF
#!/bin/bash
if [[ "\$*" == *"-t overlay"*"workdir=work,"* ]]; then
    mkdir -p work/work && chmod 000 work/work
    echo "mount: overlay: simulated failure" >&2
    exit 32
fi
exec $(command -v mount) "\$@"
EOF
    chmod +x "$ROOT/brokenov/mount"
    step kernel-fallback env WSQUASHFS_OVERLAY=auto WSQUASHFS_UMU=0 PATH="$ROOT/brokenov:$PATH" \
        "$L" "$ROMS/Solo Game.wsquashfs"

    # Partie en cours dans le namespace : vue en cours, pas relancée,
    # arrêtée par --umount.
    WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0 FAKE_SLEEP=60 \
        "$L" "$ROMS/Solo Game.wsquashfs" < /dev/null > /dev/null 2>&1 &
    BG_PIDS+=($!)
    for _ in {1..100}; do pgrep -f '^wsq-fake-game' >/dev/null && break; sleep 0.1; done
    step kernel-list   "$L" --list
    note "Solo Game vu de l'hôte : $(mounted "${ROOT}/cache/wine/sologame")"
    step kernel-again  env WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0 "$L" "$ROMS/Solo Game.wsquashfs"
    step kernel-umount "$L" --umount "$ROMS/Solo Game.wsquashfs"
    wait "${BG_PIDS[@]}" 2>/dev/null
    BG_PIDS=()
    note "partie après --umount : $(pgrep -f '^wsq-fake-game' >/dev/null && echo en cours || echo arrêtée)"
    note "verrou Solo Game : $(lock_state "sologame")"

    # Lanceur arrêté (SIGTERM d'un frontend) : la partie du namespace aussi.
    WSQUASHFS_OVERLAY=kernel WSQUASHFS_UMU=0 FAKE_SLEEP=60 \
        "$L" "$ROMS/Solo Game.wsquashfs" < /dev/null > /dev/null 2>&1 &
    pid=$!
    started="non démarrée"
    for _ in {1..100}; do pgrep -f '^wsq-fake-game' >/dev/null && { started="démarrée"; break; }; sleep 0.1; done
    # Partie jamais démarrée : la trace le dit, au lieu d'un « arrêtée »
    # qui passerait sans rien avoir vérifié.
    note "partie avant SIGTERM au lanceur : ${started}"
    kill -TERM "$pid" 2>/dev/null
    wait "$pid" 2>/dev/null
    note "partie après SIGTERM au lanceur : $(pgrep -f '^wsq-fake-game' >/dev/null && echo en cours || echo arrêtée)"
    note "verrou Solo Game : $(lock_state "sologame")"
    note "dossiers d'échange restants : $(find "${ROOT}/cache/ns" -mindepth 1 -maxdepth 1 2>/dev/null | wc -l)"
    OUT="$OUT_MAIN"
fi

# ── Résultat ───────────────────────────────────────────────────────────

# compare <attendu> <obtenu> : vrai si identiques (sinon diff affiché).
compare() {
    if [[ ! -f "$1" ]]; then
        echo "Erreur : $1 absent (tests/run-tests.sh --update pour le créer)" >&2
        return 1
    fi
    if diff -u --label attendu --label obtenu "$1" "$2"; then
        echo "✓ $(grep -c '^################ ' "$2") scénarios conformes ($(basename "$1"))"
        return 0
    fi
    echo "✗ La trace diffère de tests/$(basename "$1") (voir ci-dessus)" >&2
    return 1
}

if [[ "$UPDATE" == true ]]; then
    cp "$OUT" "$EXPECTED"
    echo "✓ ${EXPECTED} mis à jour ($(grep -c '^################ ' "$EXPECTED") scénarios)"
    if [[ -z "$KERNEL_SKIP" ]]; then
        cp "${ROOT}/actual-kernel.out" "$EXPECTED_KERNEL"
        echo "✓ ${EXPECTED_KERNEL} mis à jour ($(grep -c '^################ ' "$EXPECTED_KERNEL") scénarios)"
    else
        echo "Overlay noyau indisponible (${KERNEL_SKIP}) : ${EXPECTED_KERNEL} inchangé" >&2
    fi
    exit 0
fi
rc=0
compare "$EXPECTED" "$OUT" || rc=1
if [[ -z "$KERNEL_SKIP" ]]; then
    compare "$EXPECTED_KERNEL" "${ROOT}/actual-kernel.out" || rc=1
else
    echo "Overlay noyau indisponible (${KERNEL_SKIP}) : scénarios noyau ignorés" >&2
    # CI : des scénarios ignorés sans échec ne protègent de rien.
    [[ "${WSQ_TESTS_KERNEL:-}" == required ]] && rc=1
fi
# Agent pour wsquashfs-manager (sécurité des opérations, socket, inactivité)
# Agent : tests Go (cmd/wsquashfs-launcher, agent_test.go) via « make test »
exit "$rc"
