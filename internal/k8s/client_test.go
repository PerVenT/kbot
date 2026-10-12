package k8s

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeCA(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ca.crt")
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewClientsSendsUserTokenAndTrustsOnlyGivenCA(t *testing.T) {
	var gotAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"31","gitVersion":"v1.31.0"}`))
	}))
	defer srv.Close()

	clients, err := NewClients(srv.URL, writeCA(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	cs, err := clients("user-id-token")
	if err != nil {
		t.Fatal(err)
	}
	v, err := cs.Discovery().ServerVersion()
	if err != nil || v.GitVersion != "v1.31.0" {
		t.Fatalf("%v %+v", err, v)
	}
	if gotAuth != "Bearer user-id-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}

	// a client built for a different CA must refuse this server
	// (every httptest server shares one built-in cert, so make a fresh CA)
	bad, _ := NewClients(srv.URL, writeOtherCA(t))
	cs2, _ := bad("t")
	if _, err := cs2.Discovery().ServerVersion(); err == nil {
		t.Fatal("untrusted CA must fail TLS verification")
	}
}

func writeOtherCA(t *testing.T) string {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "other-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "other.crt")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewClientsMissingCA(t *testing.T) {
	if _, err := NewClients("https://x", filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("missing CA file must be an error")
	}
}
