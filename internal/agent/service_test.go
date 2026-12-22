package agent

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl : remplace systemctl --user, rend la liste des appels.
func fakeSystemctl(t *testing.T) *[]string {
	t.Helper()
	orig := agentSystemctl
	t.Cleanup(func() { agentSystemctl = orig })
	calls := &[]string{}
	agentSystemctl = func(action string, units ...string) error {
		*calls = append(*calls, strings.TrimSpace(action+" "+strings.Join(units, " ")))
		return nil
	}
	return calls
}

// fakeRunningAgent : un processus dont la ligne de commande contient --agent, inscrit comme agent en marche.
func fakeRunningAgent(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "sleep 30; true", "sh", "--agent")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	// La ligne de commande d'un processus tout juste lancé peut se lire vide un court instant.
	for deadline := time.Now().Add(2 * time.Second); !isAgentProcess(cmd.Process.Pid); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("faux agent : ligne de commande illisible")
		}
	}
	if err := os.MkdirAll(filepath.Dir(agentPidFile()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentPidFile(), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// TestAgentRunAlreadyRunning : un agent déjà en marche (lancé par l'icône) : --agent run sort en
// code 0 sans écouter (le service systemd ne le relance pas en boucle).
func TestAgentRunAlreadyRunning(t *testing.T) {
	agentEnv(t)
	if _, err := agentInit(nil, freePort(t)); err != nil {
		t.Fatal(err)
	}
	pid := fakeRunningAgent(t)
	_, errs := capteUI(t)
	if code := testServer().Run([]string{"run"}); code != 0 {
		t.Fatalf("code %d : %s", code, errs.String())
	}
	if !strings.Contains(errs.String(), "déjà en marche") || !strings.Contains(errs.String(), strconv.Itoa(pid)) {
		t.Errorf("message : %q", errs.String())
	}
}

func TestAgentOnOff(t *testing.T) {
	agentEnv(t)
	if _, err := agentInit(nil, freePort(t)); err != nil {
		t.Fatal(err)
	}
	calls := fakeSystemctl(t)
	testExe = "/opt/mes jeux/wsquashfs-launcher"
	out, _ := capteUI(t)
	if code := testServer().Run([]string{"on"}); code != 0 {
		t.Fatalf("on : code %d, %q", code, out.String())
	}
	data, err := os.ReadFile(agentServiceUnit())
	if err != nil {
		t.Fatal(err)
	}
	unit := string(data)
	for _, want := range []string{
		`ExecStart="/opt/mes jeux/wsquashfs-launcher" --agent run log`,
		"Restart=on-failure", "RestartSec=30",
		"StandardOutput=append:" + agentLogPath(), "WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unité sans %q :\n%s", want, unit)
		}
	}
	want := []string{"show-environment", "daemon-reload", "enable --now wsquashfs-launcher-agent.service"}
	if strings.Join(*calls, "|") != strings.Join(want, "|") {
		t.Errorf("on : appels %q, attendu %q", *calls, want)
	}
	if out.Reset(); cmdAgentStatus() == 0 && !strings.Contains(out.String(), "Démarrage par systemd : actif") {
		t.Errorf("status : %q", out.String())
	}
	*calls = nil
	out.Reset()
	if code := testServer().Run([]string{"off"}); code != 0 {
		t.Fatalf("off : code %d, %q", code, out.String())
	}
	if isFile(agentServiceUnit()) {
		t.Error("unité toujours là")
	}
	want = []string{"disable --now wsquashfs-launcher-agent.service", "daemon-reload"}
	if strings.Join(*calls, "|") != strings.Join(want, "|") {
		t.Errorf("off : appels %q, attendu %q", *calls, want)
	}
	// Déjà retiré : rien n'est appelé.
	*calls = nil
	if code := testServer().Run([]string{"off"}); code != 0 || len(*calls) != 0 {
		t.Errorf("off sans unité : code %d, appels %q", code, *calls)
	}
}

// TestRemoveAgentUnitsKeepsService : le ménage des anciennes unités (--setup, --agent stop) ne
// touche pas au service activé par --agent on.
func TestRemoveAgentUnitsKeepsService(t *testing.T) {
	agentEnv(t)
	fakeSystemctl(t)
	for _, f := range []string{agentSocketUnit(), agentServiceUnit()} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("[Unit]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	capteUI(t)
	if !removeAgentUnits() || isFile(agentSocketUnit()) {
		t.Fatal("ancien socket non retiré")
	}
	if !isFile(agentServiceUnit()) {
		t.Error("service de --agent on retiré")
	}
}

func TestSystemdExec(t *testing.T) {
	cases := map[string]string{
		"/home/deck/.local/bin/wsquashfs-launcher": "/home/deck/.local/bin/wsquashfs-launcher",
		"/opt/a b/l":   `"/opt/a b/l"`,
		`/opt/a"b/l`:   `"/opt/a\"b/l"`,
		"/opt/100%/l":  "/opt/100%%/l",
		"/opt/$HOME/l": "/opt/$$HOME/l",
	}
	for in, want := range cases {
		if got := systemdExec(in); got != want {
			t.Errorf("systemdExec(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

// writeServiceUnit : l'unité de --agent on, déjà installée.
func writeServiceUnit(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(agentServiceUnit()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentServiceUnit(), []byte(agentServiceText("/x/wsquashfs-launcher")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAgentOnWithoutSystemd : pas de systemd utilisateur (SteamBox, aibox) : --agent on refuse,
// sans rien écrire ; l'icône garde le démarrage.
func TestAgentOnWithoutSystemd(t *testing.T) {
	agentEnv(t)
	if _, err := agentInit(nil, freePort(t)); err != nil {
		t.Fatal(err)
	}
	orig := agentSystemctl
	t.Cleanup(func() { agentSystemctl = orig })
	var calls []string
	agentSystemctl = func(action string, units ...string) error {
		calls = append(calls, action)
		return errors.New("Failed to connect to bus: No medium found")
	}
	testExe = "/x/wsquashfs-launcher"
	out, errs := capteUI(t)
	if code := testServer().Run([]string{"on"}); code == 0 {
		t.Fatal("on sans systemd : code 0")
	}
	if isFile(agentServiceUnit()) {
		t.Error("unité écrite sans systemd")
	}
	if len(calls) != 1 || calls[0] != "show-environment" {
		t.Errorf("appels %q", calls)
	}
	if msg := out.String() + errs.String(); !strings.Contains(msg, "systemd utilisateur") {
		t.Errorf("message : %q", msg)
	}
}

// TestAgentStartDelegatesToSystemd : unité installée : --agent (l'icône) démarre le service au lieu
// de lancer l'agent lui-même.
func TestAgentStartDelegatesToSystemd(t *testing.T) {
	agentEnv(t)
	port := freePort(t)
	if _, err := agentInit(nil, port); err != nil {
		t.Fatal(err)
	}
	writeServiceUnit(t)
	orig := agentSystemctl
	t.Cleanup(func() { agentSystemctl = orig })
	var calls []string
	pid := 0
	agentSystemctl = func(action string, units ...string) error {
		calls = append(calls, strings.TrimSpace(action+" "+strings.Join(units, " ")))
		if action == "start" {
			pid = fakeRunningAgent(t)
			ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				return err
			}
			t.Cleanup(func() { ln.Close() })
		}
		return nil
	}
	testExe = "/bin/false"
	out, _ := capteUI(t)
	if code := testServer().Run(nil); code != 0 {
		t.Fatalf("code %d : %q", code, out.String())
	}
	if strings.Join(calls, "|") != "start wsquashfs-launcher-agent.service" {
		t.Errorf("appels %q", calls)
	}
	if !strings.Contains(out.String(), "systemd") || !strings.Contains(out.String(), strconv.Itoa(pid)) {
		t.Errorf("message : %q", out.String())
	}
}

// TestAgentStopDelegatesToSystemd : unité installée : --agent stop arrête le service (sinon
// systemd ne saurait pas l'agent arrêté).
func TestAgentStopDelegatesToSystemd(t *testing.T) {
	agentEnv(t)
	if _, err := agentInit(nil, freePort(t)); err != nil {
		t.Fatal(err)
	}
	writeServiceUnit(t)
	pid := fakeRunningAgent(t)
	if _, ok := runningAgentPid(); !ok {
		t.Fatal("faux agent non reconnu")
	}
	orig := agentSystemctl
	t.Cleanup(func() { agentSystemctl = orig })
	var calls []string
	agentSystemctl = func(action string, units ...string) error {
		calls = append(calls, strings.TrimSpace(action+" "+strings.Join(units, " ")))
		if action == "stop" && len(units) == 1 && units[0] == agentServiceName {
			p, _ := os.FindProcess(pid)
			_ = p.Kill()
			_, _ = p.Wait()
			_ = os.Remove(agentPidFile())
		}
		return nil
	}
	out, _ := capteUI(t)
	if code := testServer().Run([]string{"stop"}); code != 0 {
		t.Fatalf("code %d : %q", code, out.String())
	}
	if strings.Join(calls, "|") != "stop wsquashfs-launcher-agent.service" {
		t.Errorf("appels %q", calls)
	}
	if !strings.Contains(out.String(), "arrêté") {
		t.Errorf("message : %q", out.String())
	}
}

// TestAgentSelfExec : l'agent relancé sur place après une mise à jour (exec : même PID, déjà inscrit
// dans agent.pid) se remet à écouter au lieu de se prendre pour un autre agent (aibox, 22/12).
func TestAgentSelfExec(t *testing.T) {
	agentEnv(t)
	port := freePort(t)
	if _, err := agentInit(nil, port); err != nil {
		t.Fatal(err)
	}
	// Le shell inscrit son PID puis devient l'agent.
	cmd := exec.Command("sh", "-c", `echo $$ > "$1"; exec "$2" -test.run='^TestAgentServeHelperProcess$' -- --agent run`,
		"sh", agentPidFile(), os.Args[0])
	cmd.Env = append(os.Environ(), "WSQ_SERVE_HELPER=1")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-exited })
	for deadline := time.Now().Add(20 * time.Second); !agentListening(port); time.Sleep(20 * time.Millisecond) {
		select {
		case <-exited:
			t.Fatalf("l'agent relancé s'est arrêté : %s", out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("l'agent relancé n'écoute pas")
		}
	}
}

// TestAgentServeHelperProcess : processus d'agent de TestAgentSelfExec (n'agit qu'avec WSQ_SERVE_HELPER=1).
func TestAgentServeHelperProcess(t *testing.T) {
	if os.Getenv("WSQ_SERVE_HELPER") != "1" {
		t.Skip("processus auxiliaire")
	}
	os.Exit(testServer().Run([]string{"run"}))
}
