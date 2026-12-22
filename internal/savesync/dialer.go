package savesync

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// handshakeTimeout : négociation TLS avec une adresse (variable pour les tests).
var handshakeTimeout = 5 * time.Second

// dialer : ouvre les connexions vers une machine. Avec une adresse publique (Peer.PublicURL), elle est
// essayée quand l'adresse privée ne mène pas à la machine : rien n'y répond, ou une autre machine y
// répond (réseau étranger qui a les mêmes adresses). Le choix se fait avant toute requête, certificat
// vérifié : le jeton ne part jamais vers une autre machine et aucun envoi n'est rejoué. L'adresse qui
// a répondu sert aux connexions suivantes, l'attente n'a lieu qu'une fois par commande.
type dialer struct {
	private string // hôte:port
	public  string // hôte:port, "" sans adresse publique
	net     net.Dialer
	tls     *tls.Config
	away    atomic.Bool // l'adresse publique a répondu
}

func newDialer(peer Peer, timeout time.Duration) *dialer {
	want := strings.ToUpper(peer.Fingerprint)
	return &dialer{
		private: strings.TrimPrefix(peer.URL, "https://"),
		public:  strings.TrimPrefix(peer.PublicURL, "https://"),
		net:     net.Dialer{Timeout: timeout},
		tls: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// La chaîne de confiance n'existe pas (certificat auto-signé) : c'est l'empreinte
			// épinglée qui fait foi, dans VerifyPeerCertificate.
			InsecureSkipVerify: true,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 {
					return ErrCertPin
				}
				sum := sha256.Sum256(raw[0])
				if strings.ToUpper(hex.EncodeToString(sum[:])) != want {
					return ErrCertPin
				}
				return nil
			},
		},
	}
}

// dialTLS : http.Transport.DialTLSContext. L'adresse demandée est toujours celle de Peer.URL.
func (d *dialer) dialTLS(ctx context.Context, network, _ string) (net.Conn, error) {
	if d.public == "" {
		return d.connect(ctx, network, d.private)
	}
	if d.away.Load() {
		return d.connect(ctx, network, d.public)
	}
	conn, privateErr := d.connect(ctx, network, d.private)
	if privateErr == nil {
		return conn, nil
	}
	conn, err := d.connect(ctx, network, d.public)
	if err != nil {
		return nil, fmt.Errorf("adresse privée : %v ; adresse publique : %w", privateErr, err)
	}
	d.away.Store(true)
	return conn, nil
}

// connect : connexion TLS à addr, certificat vérifié.
func (d *dialer) connect(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	raw, err := d.net.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	cfg := d.tls.Clone()
	cfg.ServerName = host // annoncé au serveur (SNI) si c'est un nom ; pas vérifié
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("connexion chiffrée avec %s : %w", addr, err)
	}
	return conn, nil
}
