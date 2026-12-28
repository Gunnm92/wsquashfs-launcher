package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSetMachineDefault : une seule ligne de defaults.autorun change ; commentaires, ordre, autres
// clés et fins de ligne restent.
func TestSetMachineDefault(t *testing.T) {
	const key = "PROTON_DEFAULT"
	for _, c := range []struct{ name, before, value, after string }{
		{"fichier absent", "", "GE-Proton", "PROTON_DEFAULT=GE-Proton\n"},
		{"clé absente", "# à moi\nFSYNC=1\n", "UMU-Proton", "# à moi\nFSYNC=1\nPROTON_DEFAULT=UMU-Proton\n"},
		{"sans fin de ligne", "FSYNC=1", "UMU-Proton", "FSYNC=1\nPROTON_DEFAULT=UMU-Proton\n"},
		{"clé remplacée sur place", "FSR=0\nPROTON_DEFAULT=GE-Proton\nFSYNC=1\n", "proton-cachyos", "FSR=0\nPROTON_DEFAULT=proton-cachyos\nFSYNC=1\n"},
		{"clé répétée : la première est lue", "PROTON_DEFAULT=a\nPROTON_DEFAULT=b\n", "GE-Proton", "PROTON_DEFAULT=GE-Proton\n"},
		{"fins de ligne DOS", "FSR=0\r\nPROTON_DEFAULT=a\r\n", "GE-Proton", "FSR=0\r\nPROTON_DEFAULT=GE-Proton\r\n"},
		{"clé voisine intacte", "PROTON=x\n", "GE-Proton", "PROTON=x\nPROTON_DEFAULT=GE-Proton\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			path := filepath.Join(configHome(), "wsquashfs", "defaults.autorun")
			if c.before != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(c.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := New(Env{}).SetMachineDefault(key, c.value); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != c.after {
				t.Errorf("obtenu %q, attendu %q", got, c.after)
			}
		})
	}
}

// TestSetMachineDefaultRefused : mêmes refus que par le réseau, et pas de seconde ligne glissée.
func TestSetMachineDefaultRefused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for key, value := range map[string]string{"PRE": "rm", "PROTON_DEFAULT": "a\nPRE=rm", "pas une clé": "x"} {
		if err := New(Env{}).SetMachineDefault(key, value); err == nil {
			t.Errorf("%s=%q accepté", key, value)
		}
	}
}
