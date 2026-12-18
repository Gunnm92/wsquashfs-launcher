package savesync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// stallClient : client d'un serveur de test dont le handler est h ; délai d'inactivité d.
func stallClient(t *testing.T, d time.Duration, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.Certificate().Raw)
	s := New(Env{SavesDir: t.TempDir(), CacheDir: t.TempDir(), StallTimeout: d})
	return s.NewClient(Peer{Name: "m", URL: srv.URL, Token: "x", Fingerprint: hex.EncodeToString(sum[:])}, "id")
}

// within : fn rend la main en moins de 10 s (bien au-delà des délais des tests).
func within(t *testing.T, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("toujours bloqué après 10 s")
		return nil
	}
}

// TestSendStalled : la machine accepte la connexion mais ne lit jamais le corps : envoi abandonné,
// machine dite injoignable.
func TestSendStalled(t *testing.T) {
	release := make(chan struct{})
	c := stallClient(t, 300*time.Millisecond, func(http.ResponseWriter, *http.Request) { <-release })
	defer close(release)
	body := bytes.NewReader(make([]byte, 40<<20)) // au-delà des tampons du noyau
	err := within(t, func() error {
		_, err := c.Do(http.MethodPut, "/v1/saves/tar", nil, body, nil)
		return err
	})
	if !IsUnreachable(err) || !errors.Is(err, errStalled) {
		t.Errorf("erreur %v, attendu machine injoignable (transfert figé)", err)
	}
}

// TestReceiveStalled : réponse commencée puis figée : la lecture rend une erreur.
func TestReceiveStalled(t *testing.T) {
	release := make(chan struct{})
	c := stallClient(t, 300*time.Millisecond, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "debut")
		w.(http.Flusher).Flush()
		<-release
	})
	defer close(release)
	err := within(t, func() error {
		resp, err := c.Do(http.MethodGet, "/v1/saves/list", nil, nil, nil)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.ReadAll(resp.Body)
		return err
	})
	if !errors.Is(err, errStalled) {
		t.Errorf("erreur %v, attendu transfert figé", err)
	}
}

// slowReader : n blocs, un par pas (lecture ou compression locale lente).
type slowReader struct {
	n    int
	step time.Duration
}

func (r *slowReader) Read(p []byte) (int, error) {
	if r.n == 0 {
		return 0, io.EOF
	}
	r.n--
	time.Sleep(r.step)
	return copy(p, "bloc"), nil
}

// TestSlowTransferNotCut : un transfert lent mais qui avance n'est pas coupé, même s'il dure plus que
// le délai, ni un envoi dont la source locale est plus lente que le délai.
func TestSlowTransferNotCut(t *testing.T) {
	const stall = 400 * time.Millisecond
	c := stallClient(t, stall, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		for range 8 {
			time.Sleep(stall / 4)
			_, _ = w.Write(data)
			w.(http.Flusher).Flush()
		}
	})
	err := within(t, func() error {
		resp, err := c.Do(http.MethodPut, "/v1/saves/tar", nil, &slowReader{n: 2, step: stall * 3 / 2}, nil)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if want := strings.Repeat("blocbloc", 8); err == nil && string(data) != want {
			t.Errorf("reçu %q, attendu %q", data, want)
		}
		return err
	})
	if err != nil {
		t.Errorf("transfert lent coupé : %v", err)
	}
}

// TestRemoteKey : nom d'affichage connu de l'autre machine seulement ; ambigu ou inconnu : inchangé.
func TestRemoteKey(t *testing.T) {
	remote := []RemoteSave{{Name: "segaallsjeu", Label: "Jeu"}, {Name: "a", Label: "Double"}, {Name: "b", Label: "Double"}}
	for name, want := range map[string]string{"Jeu": "segaallsjeu", "Double": "k", "Inconnu": "k"} {
		if got := remoteKey(remote, name, "k"); got != want {
			t.Errorf("%s : %q, attendu %q", name, got, want)
		}
	}
}
