package imagefs

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestReadFile(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), 20000) // plusieurs blocs et un fragment
	sq := sqTestImage(t, "gzip", func(dir string) {
		_ = os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "system.reg"), []byte("reg"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "vide"), nil, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "a", "b", "gros"), big, 0o644)
	})
	img := sq.file.Name()
	for name, want := range map[string][]byte{"system.reg": []byte("reg"), "vide": {}, "a/b/gros": big} {
		if got, err := ReadFile(img, name); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s : %d octets, %v ; attendu %d", name, len(got), err, len(want))
		}
	}
	for _, name := range []string{"absent", "a/absent", "system.reg/x"} {
		if _, err := ReadFile(img, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s : %v, attendu fs.ErrNotExist", name, err)
		}
	}
	if _, err := ReadFile(img, "a"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dossier lu comme un fichier : %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	_ = os.WriteFile(bad, []byte("pas une image"), 0o644)
	if _, err := ReadFile(bad, "system.reg"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("image illisible : %v", err)
	}
}
