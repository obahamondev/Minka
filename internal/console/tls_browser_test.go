package console

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Pin the same local leaf a browser launch would pin. No trust-store
// changes or verification exceptions are necessary for the TLS handshake.
func TestBrowserLoopbackCertificate(t *testing.T) {
	a := setup(t)
	pair, _, e := a.s.LoopbackTLS()
	if e != nil {
		t.Fatal(e)
	}
	cert, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	k, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || k.Curve != elliptic.P256() || cert.IsCA {
		t.Fatal("missing browser-compatible leaf")
	}
	second, _, e := a.s.LoopbackTLS()
	if e != nil || !bytes.Equal(second.Certificate[0], pair.Certificate[0]) {
		t.Fatal("loopback certificate replaced")
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}
	server.StartTLS()
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}
	defer transport.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(t.Context(), "GET", server.URL, nil)
	resp, e := transport.RoundTrip(req)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 || resp.TLS.Version != tls.VersionTLS13 || len(resp.TLS.VerifiedChains) == 0 {
		t.Fatal("unverified TLS")
	}
}
