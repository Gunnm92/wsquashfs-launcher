package systemd

import "testing"

func TestExec(t *testing.T) {
	cases := map[string]string{
		"/home/deck/.local/bin/wsquashfs-launcher": "/home/deck/.local/bin/wsquashfs-launcher",
		"/opt/a b/l":   `"/opt/a b/l"`,
		`/opt/a"b/l`:   `"/opt/a\"b/l"`,
		"/opt/100%/l":  "/opt/100%%/l",
		"/opt/$HOME/l": "/opt/$$HOME/l",
	}
	for in, want := range cases {
		if got := Exec(in); got != want {
			t.Errorf("Exec(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestEnv(t *testing.T) {
	if got, want := Env("XDG_CONFIG_HOME", "/data/$a 100%"), `"XDG_CONFIG_HOME=/data/$a 100%%"`; got != want {
		t.Errorf("Env = %q ; attendu %q", got, want)
	}
}
