package main

// Archives des sauvegardes mises de côté (--erase, version perdante d'une synchro) : dossier des
// archives, archivage, et retrait des plus anciennes par --clean.

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"wsquashfs-launcher/internal/ui"
)

// backupDir : archives de --erase.
func backupDir() string {
	return envOr("WSQUASHFS_BACKUP_DIR", filepath.Join(os.Getenv("HOME"), ".local/share/wsquashfs/backups"))
}

// backupsKept : archives gardées par jeu ; --clean retire les plus anciennes.
const backupsKept = 3

var backupNameRe = regexp.MustCompile(`^(.*)-(\d{8}-\d{6})(-\d+)?\.tar\.(zst|gz)$`)

// pruneBackups : ne garde que les backupsKept dernières archives de chaque
// jeu, et retire les archives inachevées (.part). Les autres fichiers du
// dossier ne sont pas touchés.
func pruneBackups() (n int, size int64) {
	dir := backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	byGame := map[string][]string{}
	var doomed []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		switch m := backupNameRe.FindStringSubmatch(e.Name()); {
		case m != nil:
			byGame[m[1]] = append(byGame[m[1]], e.Name())
		case strings.HasSuffix(e.Name(), ".part"):
			doomed = append(doomed, e.Name())
		}
	}
	for _, names := range byGame {
		// L'horodatage du nom donne l'ordre ; à date égale, le suffixe -N.
		slices.SortFunc(names, func(x, y string) int {
			a, b := backupNameRe.FindStringSubmatch(x), backupNameRe.FindStringSubmatch(y)
			if a[2] != b[2] {
				return cmp.Compare(b[2], a[2])
			}
			if len(a[3]) != len(b[3]) {
				return cmp.Compare(len(b[3]), len(a[3]))
			}
			return cmp.Compare(b[3], a[3])
		})
		if len(names) > backupsKept {
			doomed = append(doomed, names[backupsKept:]...)
		}
	}
	slices.Sort(doomed)
	for _, name := range doomed {
		f := filepath.Join(dir, name)
		if st, err := os.Stat(f); err == nil && os.Remove(f) == nil {
			n++
			size += st.Size()
		}
	}
	if n > 0 {
		ui.StatusLine(ui.OK, fmt.Sprintf("Anciennes archives supprimées : %d (%s)", n, dir))
	}
	return n, size
}

// archiveUsers : archive <parent>/<member> dans backupDir, sous le nom
// <jeu>-AAAAMMJJ-HHMMSS.tar.zst (tar.gz sans zstd). L'archive n'apparaît
// sous son nom qu'une fois complète.
func archiveUsers(name, parent, member string) (string, error) {
	dir := backupDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ext, flag := "tar.zst", "--zstd"
	if _, err := exec.LookPath("zstd"); err != nil {
		ext, flag = "tar.gz", "-z"
	}
	base := filepath.Join(dir, name+"-"+time.Now().Format("20060102-150405"))
	out := base + "." + ext
	for i := 2; pathExists(out); i++ {
		out = fmt.Sprintf("%s-%d.%s", base, i, ext)
	}
	part := out + ".part"
	// « -- » : un membre qui commence par un tiret (nom de jeu, de dossier) n'est pas une option.
	if err := execQuiet("tar", flag, "-cf", part, "-C", parent, "--", member); err != nil {
		_ = os.Remove(part)
		return "", fmt.Errorf("création de l'archive : %w", err)
	}
	if err := os.Rename(part, out); err != nil {
		_ = os.Remove(part)
		return "", err
	}
	chownToTarget(dir)
	return out, nil
}

// dropBackups : supprime toutes les archives d'effacement d'un jeu (suppression définitive demandée par
// le manager, qui garde lui-même une copie). Le nom est celui des archives : « : » devient « - »,
// comme ArchiveLocal. Correspondance exacte du nom : un autre jeu au nom qui commence pareil garde
// les siennes. Retourne le nombre d'archives supprimées ; dossier absent : 0.
func dropBackups(name string) (int, error) {
	name = strings.ReplaceAll(name, ":", "-")
	dir := backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if m := backupNameRe.FindStringSubmatch(e.Name()); m != nil && e.Type().IsRegular() && m[1] == name {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !os.IsNotExist(err) {
				return n, err
			}
			n++
		}
	}
	return n, nil
}
