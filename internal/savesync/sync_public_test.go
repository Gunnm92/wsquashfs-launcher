package savesync

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countingServer : serveur HTTPS qui compte les requêtes reçues ; other : avec un autre certificat
// que celui de httptest (une autre machine). Rend aussi l'empreinte de son certificat.
func countingServer(t *testing.T, other bool) (*httptest.Server, *atomic.Int32, string) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	if other {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := x509.Certificate{SerialNumber: big.NewInt(7), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.TLS.Certificates[0].Certificate[0])
	return srv, &hits, hex.EncodeToString(sum[:])
}

// closedURL : adresse locale où rien n'écoute.
func closedURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return "https://" + l.Addr().String()
}

func publicClient(t *testing.T, private, public, fp string) *Client {
	t.Helper()
	s := New(Env{SavesDir: t.TempDir(), CacheDir: t.TempDir()})
	return s.NewClient(Peer{Name: "manager", URL: private, PublicURL: public, Token: "jeton", Fingerprint: fp}, "id")
}

func get(c *Client, hc *http.Client) error {
	resp, err := c.doWith(hc, http.MethodGet, "/v1/info", nil, nil, nil)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

// TestPublicAddress : l'adresse publique ne sert que si l'adresse privée ne mène pas au manager
// (rien n'écoute, ou une autre machine y répond : elle ne reçoit alors aucune requête, donc pas de
// jeton).
func TestPublicAddress(t *testing.T) {
	manager, hits, fp := countingServer(t, false)
	stranger, strangerHits, _ := countingServer(t, true)
	for name, private := range map[string]string{"injoignable": closedURL(t), "autre machine": stranger.URL} {
		c := publicClient(t, private, manager.URL, fp)
		for i, hc := range []*http.Client{c.http, c.slow} {
			before := hits.Load()
			if err := get(c, hc); err != nil {
				t.Errorf("%s, transport %d : %v", name, i, err)
			} else if hits.Load() != before+1 {
				t.Errorf("%s, transport %d : le manager n'a pas reçu la requête", name, i)
			}
		}
	}
	if n := strangerHits.Load(); n != 0 {
		t.Errorf("une autre machine a reçu %d requête(s), donc le jeton", n)
	}
}

// TestPublicAddressUnused : l'adresse privée répond, la publique n'est jamais contactée.
func TestPublicAddressUnused(t *testing.T) {
	manager, hits, fp := countingServer(t, false)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var dialed atomic.Int32
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			dialed.Add(1)
			conn.Close()
		}
	}()
	defer l.Close()
	c := publicClient(t, manager.URL, "https://"+l.Addr().String(), fp)
	if err := get(c, c.http); err != nil || hits.Load() != 1 || dialed.Load() != 0 {
		t.Errorf("erreur %v, %d requête(s) au manager, %d connexion(s) à l'adresse publique", err, hits.Load(), dialed.Load())
	}
}

// TestPublicAddressRemembered : l'adresse qui a répondu sert aux connexions suivantes de la même
// commande : hors de chez soi, l'attente de l'adresse privée n'a lieu qu'une fois.
func TestPublicAddressRemembered(t *testing.T) {
	manager, _, fp := countingServer(t, false)
	var conns atomic.Int32
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			conn.Close()
		}
	}()
	c := publicClient(t, "https://"+l.Addr().String(), manager.URL, fp)
	for range 3 {
		if err := get(c, c.http); err != nil {
			t.Fatal(err)
		}
		c.http.CloseIdleConnections()
	}
	if err := get(c, c.slow); err != nil {
		t.Fatal(err)
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("adresse privée essayée %d fois, attendu 1", n)
	}
}

// TestNoAddressAnswers : aucune adresse ne répond : machine injoignable, même si une autre machine
// occupe l'adresse privée ; sans adresse publique, un mauvais certificat reste signalé comme tel.
func TestNoAddressAnswers(t *testing.T) {
	_, _, fp := countingServer(t, false)
	stranger, _, _ := countingServer(t, true)
	c := publicClient(t, stranger.URL, closedURL(t), fp)
	if err := get(c, c.http); !IsUnreachable(err) || !strings.Contains(err.Error(), "adresse publique") {
		t.Errorf("deux adresses en échec : %v, attendu injoignable", err)
	}
	c = publicClient(t, stranger.URL, "", fp)
	if err := get(c, c.http); err == nil || IsUnreachable(err) || !strings.Contains(err.Error(), "empreinte du certificat") {
		t.Errorf("sans adresse publique : %v, attendu empreinte différente", err)
	}
	c = publicClient(t, closedURL(t), "", fp)
	if err := get(c, c.http); !IsUnreachable(err) || errors.Is(err, ErrCertPin) {
		t.Errorf("sans adresse publique, rien n'écoute : %v, attendu injoignable", err)
	}
}

// TestHandshakeTimeout : une machine qui accepte la connexion sans jamais négocier TLS ne bloque pas.
func TestHandshakeTimeout(t *testing.T) {
	manager, _, fp := countingServer(t, false)
	l, err := net.Listen("tcp", "127.0.0.1:0") // connexions acceptées par le noyau, jamais servies
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	old := handshakeTimeout
	handshakeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { handshakeTimeout = old })
	c := publicClient(t, "https://"+l.Addr().String(), manager.URL, fp)
	if err := within(t, func() error { return get(c, c.http) }); err != nil {
		t.Error(err)
	}
}
