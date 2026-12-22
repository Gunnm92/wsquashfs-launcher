package main

// Overlay du noyau dans un namespace utilisateur (17/10), script bash, section 4.
// L'hôte prépare les dossiers, puis se relance dans un namespace
// (unshare --map-current-user) : le namespace monte l'image (lecteur intégré),
// puis l'overlay, puis lance le jeu. Le statut revient à l'hôte par un
// fichier NS_DIR/status.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"wsquashfs-launcher/internal/ui"
)

// nsCommand : unshare vers un namespace utilisateur, mapping de l'UID courant.
func nsCommand(args ...string) *exec.Cmd {
	full := append([]string{"--user", "--map-current-user", "--mount", "--keep-caps", "--"}, args...)
	return exec.Command("unshare", full...)
}

// kernelOverlayProbe : monte un overlay de test à côté des sauvegardes (le
// système de fichiers de l'upperdir compte). "" si réussi, sinon la cause.
func kernelOverlayProbe() string {
	d := conf.savesDir
	for {
		if _, err := os.Stat(d); err == nil {
			break
		}
		d = filepath.Dir(d)
	}
	tmp, err := os.MkdirTemp(d, ".wsquashfs-probe.")
	if err != nil {
		return d + " : écriture impossible"
	}
	defer os.RemoveAll(tmp)
	script := `cd "$1" && mkdir l u w m && mount -t overlay overlay -o "lowerdir=l,upperdir=u,workdir=w,$2" m`
	cmd := nsCommand("sh", "-c", script, "_", tmp, kernelOverlayOpts)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(string(out))
	if i := strings.LastIndex(text, ": "); i >= 0 {
		text = text[i+2:]
	}
	if j := strings.Index(text, "\n"); j >= 0 {
		text = text[:j]
	}
	return text
}

// savesToKernelFormat : sauvegardes écrites par fuse-overlayfs → format de
// l'overlay noyau (dossiers opaques, fichiers supprimés = périphériques
// caractère 0/0). Faux si une conversion échoue.
func savesToKernelFormat(upper string) bool {
	var whiteouts, opaqueWh []string
	_ = filepath.Walk(upper, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		base := filepath.Base(p)
		if base == ".wh..wh..opq" {
			opaqueWh = append(opaqueWh, p)
		} else if strings.HasPrefix(base, ".wh.") && !strings.HasPrefix(base, ".wh..wh..") {
			whiteouts = append(whiteouts, p)
		}
		return nil
	})
	for _, f := range opaqueWh {
		if execQuiet("setfattr", "-n", "user.overlay.opaque", "-v", "y", filepath.Dir(f)) != nil {
			return false
		}
		_ = os.Remove(f)
	}
	out, _ := exec.Command("getfattr", "-R", "-h", "--absolute-names", "-n", "user.fuseoverlayfs.opaque", "--", upper).Output()
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "# file: ") {
			continue
		}
		d := bashPrintfB(strings.TrimPrefix(line, "# file: "))
		if execQuiet("setfattr", "-n", "user.overlay.opaque", "-v", "y", d) != nil {
			return false
		}
	}
	for _, f := range whiteouts {
		d := filepath.Dir(f)
		name := strings.TrimPrefix(filepath.Base(f), ".wh.")
		target := filepath.Join(d, name)
		if _, err := os.Lstat(target); err != nil {
			if execQuiet("mknod", target, "c", "0", "0") != nil {
				return false
			}
		}
		_ = os.Remove(f)
	}
	return true
}

// bashPrintfB : printf '%b' (séquences \\ et \ooo, comme getfattr les écrit).
func bashPrintfB(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			sb.WriteByte(s[i])
			continue
		}
		if s[i+1] == '\\' {
			sb.WriteByte('\\')
			i++
			continue
		}
		if i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				sb.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

// runInKernelOverlay : hôte, relance le lanceur dans un namespace. Ne revient
// pas si le jeu y a été lancé ; revient pour le repli sur fuse-overlayfs.
// Dossier .pc : fuse-overlayfs d'abord (squash_to_uid, inodes 32 bits), puis
// mountImage appelle folderInKernelOverlay en repli.
func runInKernelOverlay() {
	if launch.action == "mount" || launch.folderOverlay {
		return
	}
	if reason := kernelOverlayUnavailable(); reason != "" {
		if conf.overlayPref == "kernel" {
			die("overlay noyau impossible : " + reason)
		}
		if conf.overlayPref != "fuse" {
			ui.KVLine("Overlay noyau", "indisponible, "+reason)
		}
		return
	}
	if reason := kernelOverlayAttempt(); reason != "" {
		if conf.overlayPref == "kernel" {
			die("overlay noyau impossible : " + reason)
		}
		ui.KVLine("Overlay noyau", "échec, "+reason)
	}
}

// folderInKernelOverlay : dossier .pc refusé par fuse-overlayfs (bac à sable
// bwrap de Moonshine : NoNewPrivs, fusermount3 sans setuid), relancé en
// overlay noyau, le dossier comme couche basse. Ne revient pas si le jeu y a
// été lancé ; sinon renvoie la cause.
func folderInKernelOverlay() string {
	if conf.overlayPref == "fuse" {
		return "WSQUASHFS_OVERLAY=fuse"
	}
	if reason := kernelOverlayUnavailable(); reason != "" {
		return reason
	}
	// fuse-overlayfs a pu laisser son workdir à moitié créé.
	resetWorkdir(launch.workPoint)
	chownToTarget(launch.workPoint)
	return kernelOverlayAttempt()
}

// kernelOverlayAttempt : essai à vide du namespace, conversion des
// sauvegardes, puis relance dans le namespace. Ne revient pas si le jeu y a
// tourné ; sinon renvoie la cause.
func kernelOverlayAttempt() string {
	// Essai à vide : un refus (conteneur, AppArmor) donne sa cause sans message.
	var reason string
	if out, err := nsCommand("true").CombinedOutput(); err != nil {
		reason = "namespace utilisateur refusé (" + lastField(string(out)) + ")"
	} else if !savesToKernelFormat(launch.savePoint) {
		reason = "conversion des sauvegardes impossible"
	} else {
		rc, failReason, ok := stageInNamespace()
		if ok {
			exitNow(rc)
		}
		reason = failReason
	}
	return reason
}

// lastField : dernier élément après « : » d'un message d'erreur, première ligne.
func lastField(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	if j := strings.Index(s, "\n"); j >= 0 {
		s = s[:j]
	}
	return s
}

// stageInNamespace : prépare le dossier d'échange, lance le lanceur dans le
// namespace (fd du verrou transmis), attend. ok vrai si le jeu y a tourné.
func stageInNamespace() (int, string, bool) {
	launch.nsDir = filepath.Join(conf.cacheDir, "ns", strconv.Itoa(os.Getpid()))
	resetWorkdir(launch.nsDir)
	if err := os.WriteFile(filepath.Join(launch.nsDir, "game"), []byte(launch.saveKey+"\n"), 0o644); err != nil {
		ui.Warn("dossier d'échange non écrit : " + err.Error())
	}
	lower := launch.squashfsPoint
	if launch.folderOverlay {
		lower = launch.wsquashfsFile // le dossier .pc, jamais l'image
	}
	for _, l := range [][2]string{{lower, "lower"}, {launch.savePoint, "upper"}, {launch.workPoint, "work"}} {
		if err := os.Symlink(l[0], filepath.Join(launch.nsDir, l[1])); err != nil {
			ui.Warn("lien du dossier d'échange non créé : " + err.Error())
		}
	}

	cmd := exec.Command("unshare", "--user", "--map-current-user", "--mount", "--keep-caps", "--", conf.selfPath)
	cmd.Args = append(cmd.Args, launch.origArgs...)
	cmd.Env = append(os.Environ(),
		"WSQUASHFS_NS_STAGE=1",
		"WSQUASHFS_NS_DIR="+launch.nsDir,
		"WSQUASHFS_NS_LOCK_FD=3",
		"WSQUASHFS_NS_KEY="+launch.saveKey,
		"WSQUASHFS_NS_NEW="+map[bool]string{true: "1"}[launch.newPrefix],
	)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if launch.lockFile != nil {
		cmd.ExtraFiles = []*os.File{launch.lockFile}
	}
	if err := cmd.Start(); err != nil {
		return 0, "lancement impossible", false
	}
	nsPID.Store(int64(cmd.Process.Pid))
	err := cmd.Wait()
	nsPID.Store(0)
	rc := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		rc = ee.ExitCode()
	}
	status := strings.TrimSpace(readTrim(filepath.Join(launch.nsDir, "status")))
	_ = os.RemoveAll(launch.nsDir)
	launch.nsDir = ""
	if status == "ready" {
		return rc, "", true
	}
	if status == "" {
		status = "namespace utilisateur refusé"
	}
	// Montage noyau interrompu : work/ (mode 000) resté dans le workdir.
	resetWorkdir(launch.workPoint)
	chownToTarget(launch.workPoint)
	return rc, status, false
}

// mountKernelOverlayLayer : monte l'overlay noyau, chemins relatifs au
// dossier d'échange.
func mountKernelOverlayLayer() string {
	cmd := exec.Command("mount", "-t", "overlay", "overlay",
		"-o", "lowerdir=lower,upperdir=upper,workdir=work,"+kernelOverlayOpts, launch.gamePoint)
	cmd.Dir = launch.nsDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return ""
	}
	if m := lastField(string(out)); m != "" {
		return m
	}
	return "montage refusé"
}

// useKernelOverlay : dans le namespace, monte l'image puis l'overlay. Le statut
// (ready ou la cause) va dans NS_DIR/status pour l'hôte.
func useKernelOverlay() {
	writeStatus := func(s string) {
		if err := os.WriteFile(filepath.Join(launch.nsDir, "status"), []byte(s+"\n"), 0o644); err != nil {
			ui.Warn("statut du montage non écrit : " + err.Error())
		}
	}
	if err := os.WriteFile(filepath.Join(launch.nsDir, "pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		ui.Warn("pid non écrit : " + err.Error())
	}
	if launch.folderOverlay {
		// Dossier .pc : couche basse directe, pas d'image à monter.
		if msg := mountKernelOverlayLayer(); msg != "" {
			writeStatus("overlay refusé (" + msg + ")")
			exitNow(1)
		}
		writeStatus("ready")
		launch.mountMode = "overlay"
		launch.overlayKind = "kernel"
		mounted.Store(true)
		ui.KVLine("Mode", "overlay noyau (dossier .pc + overlayfs, namespace utilisateur, dossier non modifié)")
		return
	}
	sq := imageServeCmd(launch.wsquashfsFile, launch.squashfsPoint,
		"uid", strconv.Itoa(conf.wineUID), "gid", strconv.Itoa(conf.wineGID))
	sq.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	exited := make(chan struct{})
	if sq.Start() == nil {
		go func() { _ = sq.Wait(); close(exited) }()
	} else {
		close(exited)
	}
	if !waitMounted(launch.squashfsPoint, exited) {
		writeStatus("montage de l'image impossible dans le namespace")
		exitNow(1)
	}
	if msg := mountKernelOverlayLayer(); msg != "" {
		writeStatus("overlay refusé (" + msg + ")")
		exitNow(1)
	}
	writeStatus("ready")
	launch.mountMode = "overlay"
	launch.overlayKind = "kernel"
	mounted.Store(true)
	ui.KVLine("Mode", "overlay noyau (image + overlayfs, namespace utilisateur)")
}

// nsLauncherPID : PID du lanceur d'un jeu dans son namespace, pour --umount.
func nsLauncherPID(game string) (int, bool) {
	files, _ := filepath.Glob(filepath.Join(conf.cacheDir, "ns", "*", "game"))
	for _, f := range files {
		if strings.TrimSpace(readTrim(f)) != game {
			continue
		}
		dir := filepath.Dir(f)
		pid, err := strconv.Atoi(readTrim(filepath.Join(dir, "pid")))
		if err != nil {
			continue
		}
		env, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		if err != nil {
			continue
		}
		if strings.Contains(string(env), "WSQUASHFS_NS_DIR="+dir+"\x00") {
			return pid, true
		}
	}
	return 0, false
}
