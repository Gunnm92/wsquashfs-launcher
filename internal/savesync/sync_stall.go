package savesync

// Transfert figé : une machine qui accepte la connexion puis ne lit plus (ou n'écrit plus) ne ferme
// rien, et aucun délai du transport HTTP ne couvre les corps. Sans limite, la sortie d'un jeu
// attendrait sans fin, image montée et verrou tenu (18/12). La limite porte sur l'inactivité, pas sur
// la durée : une grosse sauvegarde sur un réseau lent passe tant qu'elle avance.

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// errStalled : plus aucun octet échangé pendant Env.StallTimeout.
var errStalled = errors.New("transfert figé : plus aucune donnée échangée")

// stallTimer : annule une requête quand elle attend le réseau trop longtemps d'affilée.
type stallTimer struct {
	cancel context.CancelCauseFunc

	mu    sync.Mutex
	timer *time.Timer
	done  bool
}

// wait : le réseau a la main, pour d au plus.
func (s *stallTimer) wait(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(d, func() { s.cancel(errStalled) })
		return
	}
	s.timer.Reset(d)
}

// pause : la main revient ici (lecture d'un fichier, compression, écriture) : ce temps ne compte pas.
func (s *stallTimer) pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
	}
}

// stop : fin de la surveillance ; les appels suivants à wait sont sans effet.
func (s *stallTimer) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = true
	if s.timer != nil {
		s.timer.Stop()
	}
}

// stallSend : corps envoyé. Le transport lit un bloc puis l'écrit sur le réseau : c'est entre deux
// lectures que la machine distante peut se figer. Après le dernier bloc, l'écriture finale et
// l'attente des en-têtes (ResponseHeaderTimeout) : tail.
type stallSend struct {
	io.ReadCloser
	timer   *stallTimer
	d, tail time.Duration
}

func (b *stallSend) Read(p []byte) (int, error) {
	b.timer.pause()
	n, err := b.ReadCloser.Read(p)
	if err == nil {
		b.timer.wait(b.d)
	} else {
		b.timer.wait(b.tail)
	}
	return n, err
}

// stallRecv : corps reçu. C'est pendant une lecture que la machine distante peut se figer. Close
// termine la requête (ctx).
type stallRecv struct {
	io.ReadCloser
	ctx   context.Context
	timer *stallTimer
	d     time.Duration
}

func (b *stallRecv) Read(p []byte) (int, error) {
	b.timer.wait(b.d)
	n, err := b.ReadCloser.Read(p)
	b.timer.pause()
	if err != nil && errors.Is(context.Cause(b.ctx), errStalled) {
		err = errStalled
	}
	return n, err
}

func (b *stallRecv) Close() error {
	b.timer.stop()
	err := b.ReadCloser.Close()
	b.timer.cancel(nil)
	return err
}
