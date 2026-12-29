package console

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func saveOnce(path string, block pem.Block) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = pem.Encode(f, &block); e != nil {
		return e
	}
	return f.Sync()
}

// LoopbackTLS creates a per-installation leaf, without adding a trust root
// to the browser or operating system. Pin the public certificate explicitly.
func (s *Store) LoopbackTLS() (tls.Certificate, string, error) {
	cert := filepath.Join(s.root, "loopback.crt")
	key := filepath.Join(s.root, "loopback.key")
	var empty tls.Certificate
	_, ek := os.Lstat(key)
	_, ec := os.Lstat(cert)
	if errors.Is(ek, os.ErrNotExist) && errors.Is(ec, os.ErrNotExist) {
		// Browser TLS 1.3 clients advertise ecdsa_secp256r1_sha256. A
		// client might not offer Ed25519 even when it trusts the leaf.
		priv, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return empty, "", e
		}
		serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
		if e != nil {
			return empty, "", e
		}
		now := s.now()
		tmpl := x509.Certificate{
			SerialNumber: serial.Add(serial, big.NewInt(1)), Subject: pkix.Name{CommonName: "Minka loopback"},
			NotBefore: now.Add(-time.Minute), NotAfter: now.Add(90 * 24 * time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			BasicConstraintsValid: true, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		}
		der, e := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
		if e != nil {
			return empty, "", e
		}
		kb, e := x509.MarshalPKCS8PrivateKey(priv)
		if e != nil {
			return empty, "", e
		}
		defer clear(kb)
		if e = saveOnce(key, pem.Block{Type: "PRIVATE KEY", Bytes: kb}); e != nil {
			return empty, "", e
		}
		if e = saveOnce(cert, pem.Block{Type: "CERTIFICATE", Bytes: der}); e != nil {
			return empty, "", e
		}
	}
	if !private(cert, false) || !private(key, false) {
		return empty, "", domain.ErrDenied
	}
	pair, e := LoadTLS(cert, key, "127.0.0.1")
	return pair, cert, e
}

// The operator must provision hosted TLS separately. Never serve an
// expired, foreign, unreadable or mismatched installation secret.
func LoadTLS(cert, key, host string) (tls.Certificate, error) {
	var empty tls.Certificate
	if cert == "" || key == "" || host == "" || !private(key, false) {
		return empty, domain.ErrDenied
	}
	pair, e := tls.LoadX509KeyPair(cert, key)
	if e != nil || len(pair.Certificate) == 0 {
		return empty, domain.ErrDenied
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil || leaf.IsCA || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) || leaf.VerifyHostname(host) != nil {
		return empty, domain.ErrDenied
	}
	return pair, nil
}
