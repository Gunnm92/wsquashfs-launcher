package main

// Tests du trafic de l'icône : seules les vraies modifications partent sur D-Bus, et la perte du bus
// est suivie d'une attente bornée. Sans bus : l'entrée de systray est remplacée par un compteur.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// spyMenu : entrée de menu factice, note chaque envoi.
type spyMenu struct{ calls *[]string }

func (s spyMenu) add(c string)      { *s.calls = append(*s.calls, c) }
func (s spyMenu) SetTitle(t string) { s.add("title " + t) }
func (s spyMenu) Enable()           { s.add("enable") }
func (s spyMenu) Disable()          { s.add("disable") }
func (s spyMenu) Show()             { s.add("show") }
func (s spyMenu) Hide()             { s.add("hide") }
func (s spyMenu) Check()            { s.add("check") }
func (s spyMenu) Uncheck()          { s.add("uncheck") }

// TestTrayItem : une valeur identique à la dernière envoyée (ou à celle de la création) est ignorée,
// un vrai changement part, dans les deux sens.
func TestTrayItem(t *testing.T) {
	var got []string
	item := &trayItem{menu: spyMenu{&got}, title: "Jeu"}
	steps := []struct {
		name string
		do   func()
		want []string
	}{
		{"état de création", func() { item.SetTitle("Jeu"); item.Enable(); item.Show(); item.Uncheck() }, nil},
		{"titre changé", func() { item.SetTitle("Autre"); item.SetTitle("Autre") }, []string{"title Autre"}},
		{"désactivé", func() { item.Disable(); item.Disable() }, []string{"disable"}},
		{"réactivé", func() { item.Enable(); item.Enable() }, []string{"enable"}},
		{"caché", func() { item.Hide(); item.Hide() }, []string{"hide"}},
		{"montré", func() { item.Show(); item.Show() }, []string{"show"}},
		{"coché", func() { item.Check(); item.Check() }, []string{"check"}},
		{"décoché", func() { item.Uncheck(); item.Uncheck() }, []string{"uncheck"}},
	}
	for _, s := range steps {
		got = nil
		s.do()
		if !slices.Equal(got, s.want) {
			t.Errorf("%s : envois %q, voulu %q", s.name, got, s.want)
		}
	}
}

// TestTrayRefreshAuRepos : le vrai menu, rafraîchi sans changement, n'envoie rien ; un jeu lancé ou
// une action en cours envoie ce qu'il faut.
func TestTrayRefreshAuRepos(t *testing.T) {
	trayRig(t)
	conf.savesDir, conf.cacheDir = t.TempDir(), t.TempDir()
	addGame := func(name string) {
		t.Helper()
		images := filepath.Join(conf.savesDir, ".images")
		if err := os.MkdirAll(images, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(images, name), []byte("/roms/"+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	addGame("Hollow Knight")

	a := newTrayApp()
	a.build()
	var got []string
	items := []*trayItem{a.status, a.agent, a.syncItem, a.auto, a.manager, a.pair, a.forget, a.gamesMenu,
		a.doctor, a.clean, a.update, a.updSelf, a.updRun}
	items = append(items, a.stopOne...)
	items = append(items, a.forgetOne...)
	items = append(items, a.gameSlots...)
	for _, it := range items {
		it.menu = spyMenu{&got}
	}

	a.refresh()
	if !slices.Contains(got, "title Hollow Knight") {
		t.Fatalf("premier affichage sans le jeu : %q", got)
	}
	got = nil
	a.refresh()
	if len(got) != 0 {
		t.Fatalf("au repos : %d envois (%q), voulu 0", len(got), got)
	}
	addGame("Celeste")
	a.refresh()
	if !slices.Contains(got, "title Celeste") || !slices.Contains(got, "show") {
		t.Fatalf("jeu lancé : envois %q", got)
	}
	got = nil
	a.busy.Store(true)
	a.refresh()
	if !slices.Contains(got, "title Diagnostic …") || !slices.Contains(got, "disable") {
		t.Fatalf("action en cours : envois %q", got)
	}
	a.busy.Store(false)
	got = nil
	a.refresh()
	if !slices.Contains(got, "title Diagnostic") || !slices.Contains(got, "enable") {
		t.Fatalf("action finie : envois %q", got)
	}
}

// TestTrayWaitHost : après la perte du bus, l'icône attend la zone de notification ; elle abandonne si
// le bus reste absent, jamais tant qu'il répond ; « Quitter » ou --tray stop interrompt l'attente.
func TestTrayWaitHost(t *testing.T) {
	oldRetry, oldGiveUp, oldCheck := trayBusRetry, trayBusGiveUp, trayHostCheck
	t.Cleanup(func() { trayBusRetry, trayBusGiveUp, trayHostCheck = oldRetry, oldGiveUp, oldCheck })
	trayBusRetry, trayBusGiveUp = time.Millisecond, 30*time.Millisecond
	noBus := errors.New("pas de bus")

	start, calls := time.Now(), 0
	trayHostCheck = func() error {
		// Bus présent sans zone de notification plus longtemps que le délai d'abandon, puis prête.
		if calls++; time.Since(start) < 3*trayBusGiveUp {
			return errNoTrayHost
		}
		return nil
	}
	if !newTrayApp().waitHost() || calls < 2 {
		t.Fatal("zone de notification revenue tard : attente abandonnée")
	}

	trayHostCheck = func() error { return noBus }
	if newTrayApp().waitHost() {
		t.Fatal("bus jamais revenu : attente réussie")
	}

	// Action en cours : pas de relance tant qu'elle n'est pas finie.
	trayHostCheck = func() error { return nil }
	a := newTrayApp()
	a.busy.Store(true)
	done := make(chan bool, 1)
	go func() { done <- a.waitHost() }()
	select {
	case <-done:
		t.Fatal("relance pendant une action en cours")
	case <-time.After(60 * time.Millisecond):
	}
	a.stop()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("attente interrompue : relance demandée")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("attente non interrompue")
	}
	if a.ctx.Err() != context.Canceled {
		t.Fatal("contexte non annulé")
	}
}
