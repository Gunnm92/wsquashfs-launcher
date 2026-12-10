package main

// Parcours de dossiers et commandes utilitaires (find -xdev, montages).

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"wsquashfs-launcher/internal/imagefs"
)

// walkTree : parcourt root (sans suivre les liens, comme find -xdev) et
// appelle fn pour chaque entrée du même système de fichiers que dev.
func walkTree(root string, dev uint64, fn func(path string, info os.FileInfo)) {
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Sys().(*syscall.Stat_t).Dev != dev {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fn(p, info)
		return nil
	})
}

// isMountPoint : vrai si path est un point de montage (mountpoint -q).
func isMountPoint(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		// Démon FUSE mort : le montage est toujours là, mais illisible.
		return errors.Is(err, syscall.ENOTCONN)
	}
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return false
	}
	return st.Sys().(*syscall.Stat_t).Dev != parent.Sys().(*syscall.Stat_t).Dev
}

// mountedPaths : chemins des montages (lus dans /proc/self/mountinfo).
func mountedPaths() []string {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) > 4 {
			out = append(out, strings.ReplaceAll(fields[4], `\040`, " "))
		}
	}
	return out
}

// execQuiet : exécute une commande, sorties ignorées.
func execQuiet(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	return cmd.Run()
}

// imageReadFile : contenu d'un fichier de l'image, sans la monter (lecteur
// intégré ; unsquashfs pour les images qu'il ne sait pas lire, lzo et lzma).
// Fichier absent : fs.ErrNotExist.
func imageReadFile(image, file string) ([]byte, error) {
	data, err := imagefs.ReadFile(image, file)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	if !cmdOK("unsquashfs", "-s", image) {
		return nil, err
	}
	if data, catErr := exec.Command("unsquashfs", "-cat", image, file).Output(); catErr == nil {
		return data, nil
	}
	return nil, fmt.Errorf("%s : %w", file, fs.ErrNotExist)
}

// squashfsCat : contenu d'un fichier de l'image, "" si absent ou illisible.
func squashfsCat(image, file string) string {
	data, _ := imageReadFile(image, file)
	return string(data)
}

// imageHasFile : le fichier est dans l'image ; erreur si elle est illisible.
func imageHasFile(image, file string) (bool, error) {
	_, err := imageReadFile(image, file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// isFile : fichier ordinaire (test -f).
func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// isExecutable : fichier ordinaire exécutable (test -x).
func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// pathExists : le chemin existe (un lien cassé compte).
func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// runCmd exécute une commande avec le terminal pour sortie et entrée.
func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// cmdOK : vrai si la commande réussit (sortie ignorée).
func cmdOK(name string, args ...string) bool {
	return execQuiet(name, args...) == nil
}
