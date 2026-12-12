package agent

// Démarrage de l'agent par un service systemd utilisateur (--agent on | off), facultatif : pour une
// machine dont la session n'ouvre pas de bureau (Steam Deck en Big Picture), où l'icône, lancée par
// l'autostart du bureau, ne démarre pas l'agent. C'est le même agent (TLS épinglé, jeton) ; rien de
// plus n'est exposé que ce que l'icône ouvre déjà à chaque session de bureau. Conception :
// docs/superpowers/specs/2026-12-12-agent-service-design.md.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"wsquashfs-launcher/internal/ui"
)

// agentServiceName : unité du service, d'un autre nom que l'ancien wsquashfs-agent.service que
// removeAgentUnits retire encore (--setup, --agent stop).
const agentServiceName = "wsquashfs-launcher-agent.service"

// agentServiceUnit : fichier de l'unité (~/.config/systemd/user).
func agentServiceUnit() string {
	return filepath.Join(configHome(), "systemd", "user", agentServiceName)
}

// systemdExec : chemin du lanceur pour ExecStart : entre guillemets s'il contient des blancs ou un
// guillemet (\ et " échappés), % et $ doublés (spécificateurs et variables de systemd).
func systemdExec(exe string) string {
	exe = strings.NewReplacer("%", "%%", "$", "$$").Replace(exe)
	if !strings.ContainsAny(exe, " \t\"\\'") {
		return exe
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(exe) + `"`
}

// agentServiceText : contenu de l'unité. L'agent déjà en marche (lancé par l'icône) : --agent run
// sort en code 0, sans relance ; arrêté par --agent stop (SIGTERM, code 0) : pas de relance non plus.
func agentServiceText(exe string) string {
	log := agentLogPath()
	return "[Unit]\n" +
		"Description=wsquashfs-launcher : agent du manager\n" +
		"After=network-online.target\n" +
		"\n[Service]\n" +
		"Type=simple\n" +
		"ExecStart=" + systemdExec(exe) + " --agent run log\n" +
		"Restart=on-failure\n" +
		"RestartSec=30\n" +
		"StandardOutput=append:" + log + "\n" +
		"StandardError=append:" + log + "\n" +
		"\n[Install]\n" +
		"WantedBy=default.target\n"
}

// cmdAgentOn : --agent on. Écrit l'unité, l'active et la démarre (l'agent en marche reste : le
// service sort aussitôt, il prendra le relais au prochain démarrage).
func (s *Server) cmdAgentOn() int {
	if !agentConfigured() {
		ui.Error("agent non initialisé : « wsquashfs-launcher --agent » d'abord")
		return 1
	}
	exe := ""
	if s.env.Exe != nil {
		exe = s.env.Exe()
	}
	if exe == "" {
		ui.Error("chemin du lanceur inconnu")
		return 1
	}
	if err := agentSystemctl("show-environment"); err != nil {
		ui.StatusLine(ui.Fail, "Pas de systemd utilisateur sur cette machine ("+err.Error()+") : l'icône garde le démarrage de l'agent")
		return 1
	}
	path := agentServiceUnit()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		ui.Error("unité systemd : " + err.Error())
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(agentLogPath()), 0o755); err != nil {
		ui.Error("journal de l'agent : " + err.Error())
		return 1
	}
	if err := os.WriteFile(path, []byte(agentServiceText(exe)), 0o644); err != nil {
		ui.Error("unité systemd : " + err.Error())
		return 1
	}
	err := errors.Join(agentSystemctl("daemon-reload"), agentSystemctl("enable", "--now", agentServiceName))
	if err != nil {
		_ = agentSystemctl("disable", agentServiceName)
		_ = os.Remove(path)
		_ = agentSystemctl("daemon-reload")
		ui.StatusLine(ui.Fail, "Démarrage par systemd : "+err.Error()+" (unité retirée)")
		return 1
	}
	ui.StatusLine(ui.OK, "Agent démarré par systemd, à chaque démarrage de la machine (Big Picture compris) : "+path)
	return 0
}

// cmdAgentOff : --agent off. Désactive et retire l'unité ; l'agent en marche est arrêté avec elle
// s'il venait du service.
func cmdAgentOff() int {
	path := agentServiceUnit()
	if !isFile(path) {
		ui.StatusLine(ui.Skip, "Pas de démarrage par systemd")
		return 0
	}
	disableErr := agentSystemctl("disable", "--now", agentServiceName)
	if err := os.Remove(path); err != nil {
		ui.StatusLine(ui.Fail, "Démarrage par systemd : "+err.Error())
		return 1
	}
	_ = agentSystemctl("daemon-reload")
	if disableErr != nil {
		ui.StatusLine(ui.Info, "systemctl disable : "+disableErr.Error())
	}
	ui.StatusLine(ui.OK, "Démarrage par systemd retiré")
	return 0
}

// serviceInstalled : --agent on a installé le service : --agent et --agent stop (l'icône comprise)
// passent par systemd, qui sait alors l'agent arrêté ou en marche. Ailleurs (pas de systemd
// utilisateur, ou service non demandé), l'agent est lancé et arrêté directement.
func serviceInstalled() bool { return isFile(agentServiceUnit()) }

// startService : --agent quand le service est installé. Démarre l'unité et attend l'écoute.
func startService(port int) int {
	if err := agentSystemctl("start", agentServiceName); err != nil {
		ui.StatusLine(ui.Fail, "Agent : démarrage par systemd impossible : "+err.Error())
		return 1
	}
	if !waitAgentUp(port, 0, agentStartWait) {
		ui.StatusLine(ui.Fail, fmt.Sprintf("Agent (systemd) : pas en écoute sur le port %d après %s, journal : %s",
			port, durationText(agentStartWait), agentLogPath()))
		return 1
	}
	pid, _ := runningAgentPid()
	ui.StatusLine(ui.OK, fmt.Sprintf("Agent démarré par systemd (pid %d, port %d), journal : %s", pid, port, agentLogPath()))
	return 0
}

// stopService : --agent stop quand le service est installé. Arrête l'unité ; un agent encore en
// marche venait d'ailleurs (lancé avant --agent on) : l'arrêt direct s'en charge ensuite. Vrai si
// plus aucun agent ne tourne.
func stopService() bool {
	if err := agentSystemctl("stop", agentServiceName); err != nil {
		ui.StatusLine(ui.Info, "systemctl stop : "+err.Error())
	}
	if _, ok := runningAgentPid(); ok {
		return false
	}
	ui.StatusLine(ui.OK, "Agent arrêté (systemd)")
	return true
}
