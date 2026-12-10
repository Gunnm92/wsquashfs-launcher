package main

// Entrées du menu de l'icône, sans trafic inutile. systray envoie ItemsPropertiesUpdated et
// LayoutUpdated à chaque SetTitle, Enable, Show…, même sans changement, et le bureau relit alors tout
// le menu : rafraîchir toutes les entrées toutes les 10 s faisait des centaines de signaux au repos.

import "fyne.io/systray"

// trayMenu : ce que trayItem demande à une entrée de systray (remplacée dans les tests).
type trayMenu interface {
	SetTitle(string)
	Enable()
	Disable()
	Show()
	Hide()
	Check()
	Uncheck()
}

// trayItem : entrée du menu qui retient ce que le bureau affiche et n'envoie que les changements.
// Modifiée avec trayApp.mu tenu. Valeur zéro des champs : état d'une entrée à sa création (active,
// visible, non cochée).
type trayItem struct {
	menu     trayMenu
	title    string
	disabled bool
	hidden   bool
	checked  bool
}

// newTrayItem : enveloppe une entrée qui vient d'être créée avec ce titre, non cochée.
func newTrayItem(item *systray.MenuItem, title string) *trayItem {
	return &trayItem{menu: item, title: title}
}

// change : note la valeur et dit si elle diffère de la dernière envoyée.
func change[T comparable](last *T, v T) bool {
	if *last == v {
		return false
	}
	*last = v
	return true
}

func (t *trayItem) SetTitle(title string) {
	if change(&t.title, title) {
		t.menu.SetTitle(title)
	}
}

func (t *trayItem) Enable() {
	if change(&t.disabled, false) {
		t.menu.Enable()
	}
}

func (t *trayItem) Disable() {
	if change(&t.disabled, true) {
		t.menu.Disable()
	}
}

func (t *trayItem) Show() {
	if change(&t.hidden, false) {
		t.menu.Show()
	}
}

func (t *trayItem) Hide() {
	if change(&t.hidden, true) {
		t.menu.Hide()
	}
}

func (t *trayItem) Check() {
	if change(&t.checked, true) {
		t.menu.Check()
	}
}

func (t *trayItem) Uncheck() {
	if change(&t.checked, false) {
		t.menu.Uncheck()
	}
}
