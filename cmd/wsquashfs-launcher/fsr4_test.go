package main

import (
	"os"
	"testing"
)

// FSR4=1 sous Proton : demandé à Proton, sans exiger la DLL réservée à Wine.
func TestResolveFsr4UnderProton(t *testing.T) {
	old := launch
	t.Cleanup(func() { launch = old })
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WSQUASHFS_FSR4_DIR", "")
	for _, c := range []struct{ fsr4, amd, umu, preset, want string }{
		{"1", "1", "umu-run", "", "1"},
		{"1", "1", "umu-run", "4.0.0", "4.0.0"},
		{"0", "1", "umu-run", "", ""},
		{"1", "0", "umu-run", "", ""},
		{"1", "1", "", "", ""},
	} {
		t.Setenv("PROTON_FSR4_UPGRADE", c.preset)
		launch.fsr4, launch.hasAMD, launch.umuRun = c.fsr4, c.amd, c.umu
		resolveFsr4()
		if got := os.Getenv("PROTON_FSR4_UPGRADE"); got != c.want {
			t.Errorf("%+v : PROTON_FSR4_UPGRADE=%q", c, got)
		}
		if launch.fsr4On != "0" {
			t.Errorf("%+v : DLL de Wine posée", c)
		}
	}
}
