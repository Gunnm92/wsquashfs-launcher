package main

// Perte du bus de session par l'icône (bus arrêté, ou icône déconnectée par lui). systray ne se
// reconnecte pas : l'icône se ferme, attend le retour du bus et de la zone de notification, puis se
// relance à neuf (trayRun).

import (
	"errors"
	"log"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

// trayResume : argument de « --tray run » quand l'icône se relance après la perte du bus (interne).
const trayResume = "resume"

// Attente du bus. Variables : remplacées dans les tests.
var (
	trayBusRetry  = 5 * time.Second // entre deux essais (et au moins autant entre deux relances)
	trayBusGiveUp = 2 * time.Minute // bus absent aussi longtemps : session finie, l'icône s'arrête
	trayHostCheck = trayHostError
)

// watchBus : ferme l'icône quand sa connexion au bus est perdue. Sans effet pendant une sortie
// demandée (systray ferme alors lui-même la connexion).
func (a *trayApp) watchBus(conn *dbus.Conn) {
	<-conn.Context().Done()
	if !a.closing.CompareAndSwap(false, true) {
		return
	}
	a.lost.Store(true)
	log.Print("bus de session perdu : l'icône revient quand il répond de nouveau")
	systray.Quit()
}

// waitHost : attend le bus et la zone de notification, hors d'une action en cours. Faux si l'arrêt de
// l'icône est demandé, ou si le bus reste absent trayBusGiveUp ; un bus présent sans zone de
// notification (bureau bloqué ou en cours de relance) est attendu sans limite.
func (a *trayApp) waitHost() bool {
	seen := time.Now()
	for {
		select {
		case <-a.ctx.Done():
			return false
		case <-time.After(trayBusRetry):
		}
		err := trayHostCheck()
		switch {
		case err == nil && !a.busy.Load() && !a.pairing.Load():
			return true
		case err == nil || errors.Is(err, errNoTrayHost):
			seen = time.Now()
		case time.Since(seen) > trayBusGiveUp:
			log.Printf("icône arrêtée : %v", err)
			return false
		}
	}
}
