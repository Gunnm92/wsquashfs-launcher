package main

// Fin d'une partie dont le lanceur a été tué (session de streaming fermée, SIGKILL) : il n'a pas pu la
// signaler. L'agent, hors de cette session, l'apprend du noyau : inotify prévient quand le verrou du jeu est
// refermé. Aucune minuterie, aucune lecture répétée.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"wsquashfs-launcher/internal/agent"
	"wsquashfs-launcher/internal/ui"
)

// watchedGame : partie en cours suivie par l'agent. lock reste ouvert : l'essai du verrou n'ouvre ni ne
// referme le fichier, sinon il se préviendrait lui-même.
type watchedGame struct {
	playing agent.Playing
	lock    *os.File
}

type sessionWatch struct {
	events   *os.File // inotify
	sessions int      // surveillance du dossier des sessions
	games    map[int]watchedGame
	lost     func(agent.Playing)
}

// newSessionWatch : suit les parties ; lost est appelé pour chacune dont le lanceur a disparu sans la signaler.
func newSessionWatch(lost func(agent.Playing)) (*sessionWatch, error) {
	for _, dir := range []string{sessionDir(), filepath.Join(conf.cacheDir, "locks")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		chownToTarget(dir)
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	w := &sessionWatch{events: os.NewFile(uintptr(fd), "inotify"), games: map[int]watchedGame{}, lost: lost}
	if w.sessions, err = w.add(sessionDir(), unix.IN_MOVED_TO|unix.IN_DELETE); err != nil {
		w.close()
		return nil, err
	}
	w.scan(true)
	return w, nil
}

func (w *sessionWatch) close() { _ = w.events.Close() }

func (w *sessionWatch) add(path string, mask uint32) (wd int, err error) {
	conn, err := w.events.SyscallConn()
	if err != nil {
		return 0, err
	}
	if e := conn.Control(func(fd uintptr) { wd, err = unix.InotifyAddWatch(int(fd), path, mask) }); e != nil {
		return 0, e
	}
	return wd, err
}

// readSession : session écrite par writeSession ; faux si elle a disparu ou est illisible.
func readSession(name string) (agent.Playing, bool) {
	var p agent.Playing
	data, err := os.ReadFile(filepath.Join(sessionDir(), name+".json"))
	return p, err == nil && json.Unmarshal(data, &p) == nil && p.Game == name
}

// scan : toutes les sessions présentes. first (démarrage de l'agent) : une session orpheline est retirée sans
// rien signaler, l'annonce `online` qui suit fait relire l'état au manager.
func (w *sessionWatch) scan(first bool) {
	files, _ := filepath.Glob(filepath.Join(sessionDir(), "*.json"))
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if first && !gameRunning(gameKey(name)) {
			removeSession(name)
			continue
		}
		w.follow(name)
	}
}

func (w *sessionWatch) follow(name string) {
	p, ok := readSession(name)
	if !ok {
		return
	}
	path := lockPath(gameKey(name))
	lock, err := os.Open(path)
	if err != nil {
		return // partie sans verrou (dossier non inscriptible) : rien à surveiller
	}
	wd, err := w.add(path, unix.IN_CLOSE)
	if err != nil {
		_ = lock.Close()
		return
	}
	if old, ok := w.games[wd]; ok {
		_ = old.lock.Close()
	}
	w.games[wd] = watchedGame{playing: p, lock: lock}
	w.check(wd) // lanceur disparu avant la surveillance
}

func (w *sessionWatch) forget(wd int) {
	g, ok := w.games[wd]
	if !ok {
		return
	}
	delete(w.games, wd)
	if conn, err := w.events.SyscallConn(); err == nil {
		_ = conn.Control(func(fd uintptr) { _, _ = unix.InotifyRmWatch(int(fd), uint32(wd)) })
	}
	_ = g.lock.Close()
}

// check : le verrou du jeu a été refermé par quelqu'un ; libre alors que la session est là : lanceur tué.
func (w *sessionWatch) check(wd int) {
	g, ok := w.games[wd]
	if !ok {
		return
	}
	fd := int(g.lock.Fd())
	if unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB) != nil {
		return // encore tenu : le jeu tourne
	}
	_ = unix.Flock(fd, unix.LOCK_UN)
	p, left := readSession(g.playing.Game)
	w.forget(wd)
	if left && p == g.playing {
		removeSession(p.Game)
		w.lost(p)
	}
}

// run : traite les événements jusqu'à close.
func (w *sessionWatch) run() {
	defer func() {
		for wd := range w.games {
			w.forget(wd)
		}
	}()
	buf := make([]byte, 16*(unix.SizeofInotifyEvent+unix.NAME_MAX+1))
	for {
		n, err := w.events.Read(buf)
		if err != nil {
			return
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off])) //nolint:gosec // format du noyau
			end := off + unix.SizeofInotifyEvent + int(ev.Len)
			name := strings.TrimRight(string(buf[off+unix.SizeofInotifyEvent:end]), "\x00")
			w.handle(int(ev.Wd), ev.Mask, name)
			off = end
		}
	}
}

func (w *sessionWatch) handle(wd int, mask uint32, file string) {
	name, isSession := strings.CutSuffix(file, ".json")
	switch {
	case mask&unix.IN_Q_OVERFLOW != 0: // événements perdus : tout est revu une fois
		for wd := range w.games {
			w.check(wd)
		}
		w.scan(false)
	case wd == w.sessions && isSession && mask&unix.IN_MOVED_TO != 0:
		w.follow(name)
	case wd == w.sessions && isSession && mask&unix.IN_DELETE != 0:
		for wd, g := range w.games {
			if g.playing.Game == name {
				w.forget(wd)
			}
		}
	case mask&unix.IN_CLOSE != 0:
		w.check(wd)
	}
}

// watchSessions : suivi des parties par l'agent, tant qu'il tourne.
func watchSessions() {
	w, err := newSessionWatch(func(p agent.Playing) {
		ui.Note("Lanceur arrêté sans signaler la fin de " + p.Game + " : signalée au manager")
		go notifyGameExit(p.Game, time.Unix(p.Since, 0), nil)
	})
	if err != nil {
		ui.Note("Arrêts brutaux de jeux non suivis : " + err.Error())
		return
	}
	w.run()
}
