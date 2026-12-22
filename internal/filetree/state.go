package filetree

import (
	"os"
	"path/filepath"
	"syscall"
)

// WithLock : exécute fn en tenant le verrou de path (flock sur « path.lock », gardé d'une fois sur
// l'autre), entre goroutines comme entre processus. Le dossier est créé (700) s'il manque. Le verrou
// n'est pas réentrant : fn ne le reprend pas, et n'attend pas le réseau.
func WithLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // libère le verrou
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return err
	}
	return fn()
}

// LogMax : taille à partir de laquelle un journal est mis de côté (RotateLog).
const LogMax = 5 << 20

// RotateLog : journal de plus de limit octets recopié dans « path.old » (qui remplace le précédent)
// puis vidé. Vidé et non renommé : le processus qui y écrit en ajout (O_APPEND) continue au début.
func RotateLog(path string, limit int64) error {
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() <= limit {
		return nil
	}
	if err := CopyFile(path, path+".old", st.Mode().Perm()); err != nil {
		return err
	}
	return os.Truncate(path, 0)
}
