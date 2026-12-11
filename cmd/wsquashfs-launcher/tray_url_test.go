package main

// Tests de l'ouverture d'une adresse : faux portail sur un bus privé (dbus-daemon), faux xdg-open.

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

const testURL = "http://10.0.0.5:8765"

// fakePortal : OpenURI note l'adresse reçue et répond code par le signal Response.
type fakePortal struct {
	conn *dbus.Conn
	code uint32
	got  chan string
}

func (p *fakePortal) OpenURI(parent, uri string, _ map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p.got <- uri
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/1_1/t")
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = p.conn.Emit(path, portalRequest+".Response", p.code, map[string]dbus.Variant{})
	}()
	return path, nil
}

// testBus : bus de session privé ; le test est sauté sans dbus-daemon.
func testBus(t *testing.T) {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon absent")
	}
	conf := filepath.Join(t.TempDir(), "bus.conf")
	writeTestFile(t, conf, `<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen>
<policy context="default"><allow send_destination="*" eavesdrop="true"/>
<allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`, 0o644)
	cmd := exec.Command(bin, "--config-file="+conf, "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))
}

func writeTestFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// fakeXdgOpen : seul xdg-open du PATH ; note son argument dans le fichier rendu et sort avec code.
func fakeXdgOpen(t *testing.T, code string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	writeTestFile(t, filepath.Join(dir, "xdg-open"),
		"#!/bin/sh\nprintf %s \"$1\" >'"+log+"'\necho 'pas de navigateur' >&2\nexit "+code+"\n", 0o755)
	t.Setenv("PATH", dir)
	return log
}

// TestOpenURLPortail : le portail ouvre l'adresse sans xdg-open ; une annulation n'est pas un échec ;
// son échec passe par xdg-open.
func TestOpenURLPortail(t *testing.T) {
	for _, c := range []struct {
		name string
		code uint32
		xdg  bool
	}{{"ouverte", 0, false}, {"annulée", 1, false}, {"échec", 2, true}} {
		t.Run(c.name, func(t *testing.T) {
			testBus(t)
			conn, err := dbus.ConnectSessionBus()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			p := &fakePortal{conn: conn, code: c.code, got: make(chan string, 1)}
			if err := conn.Export(p, portalPath, portalOpenURI); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.RequestName(portalName, 0); err != nil {
				t.Fatal(err)
			}
			log := fakeXdgOpen(t, "0")
			start := time.Now()
			if err := openURL(testURL); err != nil {
				t.Fatalf("openURL : %v", err)
			}
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("réponse du portail non reçue (%s)", d)
			}
			select {
			case got := <-p.got:
				if got != testURL {
					t.Errorf("adresse reçue par le portail : %q", got)
				}
			default:
				t.Error("portail non appelé")
			}
			if isFile(log) != c.xdg {
				t.Errorf("xdg-open appelé : %v, voulu %v", isFile(log), c.xdg)
			}
		})
	}
}

// TestOpenURLSansPortail : bus sans portail, ou pas de bus : xdg-open, dont l'échec est rendu.
func TestOpenURLSansPortail(t *testing.T) {
	check := func(t *testing.T) {
		log := fakeXdgOpen(t, "0")
		if err := openURL(testURL); err != nil {
			t.Fatalf("openURL : %v", err)
		}
		if got, _ := os.ReadFile(log); string(got) != testURL {
			t.Errorf("adresse reçue par xdg-open : %q", got)
		}
		fakeXdgOpen(t, "3")
		if err := openURL(testURL); err == nil || !strings.Contains(err.Error(), testURL) {
			t.Errorf("échec de xdg-open : %v, voulu une erreur avec l'adresse", err)
		}
		t.Setenv("PATH", t.TempDir())
		if err := openURL(testURL); err == nil {
			t.Error("xdg-open absent : erreur voulue")
		}
	}
	t.Run("bus sans portail", func(t *testing.T) { testBus(t); check(t) })
	t.Run("pas de bus", func(t *testing.T) {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "absent"))
		check(t)
	})
}
