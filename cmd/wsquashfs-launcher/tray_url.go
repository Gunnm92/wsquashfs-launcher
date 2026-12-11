package main

// Ouverture d'une adresse web depuis l'icône. Le portail du bureau (D-Bus, commun à KDE, GNOME et
// XFCE) d'abord : il tourne dans la session et connaît le navigateur choisi, quel que soit
// l'environnement de l'icône. xdg-open, qui dépend de cet environnement, en secours.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	portalName    = "org.freedesktop.portal.Desktop"
	portalPath    = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalOpenURI = "org.freedesktop.portal.OpenURI"
	portalRequest = "org.freedesktop.portal.Request"

	portalCallWait  = 10 * time.Second // réponse à l'appel (le portail peut avoir à démarrer)
	portalReplyWait = 2 * time.Minute  // résultat : le portail peut demander quelle application utiliser
	xdgOpenWait     = 10 * time.Second // au-delà, xdg-open est devenu le navigateur lui-même
)

// openURL : ouvre url dans le navigateur de la session.
func openURL(url string) error {
	err := portalOpen(url)
	if err == nil {
		return nil
	}
	log.Printf("portail : %v ; essai avec xdg-open", err)
	if err := xdgOpen(url); err != nil {
		return fmt.Errorf("%s : %w", url, err)
	}
	return nil
}

// portalOpen : demande l'ouverture au portail et attend son résultat. Une annulation par
// l'utilisateur n'est pas une erreur. Connexion à part : le portail abandonne la demande quand elle
// se ferme, et celle de l'icône ne reçoit aucun signal de plus.
func portalOpen(url string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	// Abonnement avant l'appel : la réponse peut arriver aussitôt après lui.
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(portalRequest), dbus.WithMatchMember("Response")); err != nil {
		return err
	}
	replies := make(chan *dbus.Signal, 8)
	conn.Signal(replies)

	ctx, cancel := context.WithTimeout(context.Background(), portalCallWait)
	defer cancel()
	var request dbus.ObjectPath
	if err := conn.Object(portalName, portalPath).CallWithContext(ctx, portalOpenURI+".OpenURI", 0,
		"", url, map[string]dbus.Variant{}).Store(&request); err != nil {
		return err
	}
	timeout := time.After(portalReplyWait)
	for {
		select {
		case s, ok := <-replies:
			if !ok {
				return nil // bus perdu après l'acceptation : ne pas ouvrir deux fois
			}
			if s.Path != request || len(s.Body) == 0 {
				continue
			}
			if code, _ := s.Body[0].(uint32); code > 1 { // 0 : ouverte, 1 : annulée
				return fmt.Errorf("ouverture refusée (code %d)", code)
			}
			return nil
		case <-timeout:
			return nil // demande acceptée, choix de l'application laissé sans réponse
		}
	}
}

// xdgOpen : xdg-open dans sa propre session. Seul un échec rapide est rendu. Son code 0 ne prouve pas
// l'ouverture : il le rend aussi quand l'outil du bureau manque.
func xdgOpen(url string) error {
	cmd := exec.Command("xdg-open", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("xdg-open en échec (code %d)", ee.ExitCode())
		}
		return err
	case <-time.After(xdgOpenWait):
		return nil
	}
}
