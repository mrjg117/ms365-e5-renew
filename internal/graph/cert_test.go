package graph_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zhdsmy/ms365-e5-renew/internal/graph"
)

func testRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return key
}

func pkcs1PEM(key *rsa.PrivateKey) string {
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))
}

func pkcs8PEM(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

type capturedAssertion struct {
	form   map[string]string
	header map[string]string
	claims map[string]any
	jti    string
}

func verifyAssertion(t *testing.T, raw string, pub *rsa.PublicKey, audience, clientID string, now time.Time) capturedAssertion {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT has %d parts, want 3", len(parts))
	}
	enc := base64.RawURLEncoding
	hdrBytes, err := enc.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	clmBytes, err := enc.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	sig, err := enc.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("verify RS256 signature: %v", err)
	}
	var hdr, clm map[string]any
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	if err := json.Unmarshal(clmBytes, &clm); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if hdr["alg"] != "RS256" || hdr["typ"] != "JWT" {
		t.Fatalf("header = %v", hdr)
	}
	if clm["aud"] != audience || clm["iss"] != clientID || clm["sub"] != clientID {
		t.Fatalf("claims = %v", clm)
	}
	nbf, ok1 := clm["nbf"].(float64)
	exp, ok2 := clm["exp"].(float64)
	if !ok1 || !ok2 || int64(nbf) != now.Unix() || int64(exp) != now.Add(5*time.Minute).Unix() {
		t.Fatalf("invalid nbf/exp: %v", clm)
	}
	jti, _ := clm["jti"].(string)
	if len(jti) != 32 {
		t.Fatalf("jti = %q, want 32 hex chars", jti)
	}
	x5t, _ := hdr["x5t"].(string)
	return capturedAssertion{
		header: map[string]string{"alg": hdr["alg"].(string), "typ": hdr["typ"].(string), "x5t": x5t},
		claims: clm,
		jti:    jti,
	}
}

func TestTokenSourceClientCertificate(t *testing.T) {
	key := testRSAKey(t)
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	clientID := "11111111-2222-3333-4444-555555555555"

	var (
		mu      sync.Mutex
		form    map[string]string
		lastJWT string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		mu.Lock()
		form = make(map[string]string, len(r.PostForm))
		for k, v := range r.PostForm {
			form[k] = v[0]
		}
		lastJWT = form["client_assertion"]
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "cert-tok", "expires_in": 3600})
	}))
	defer srv.Close()

	audience := srv.URL + "/contoso.onmicrosoft.com/oauth2/v2.0/token"
	ts := &graph.TokenSource{
		Creds: graph.Credentials{
			Mode:     graph.AuthClientCertificate,
			Tenant:   "contoso.onmicrosoft.com",
			ClientID: clientID,
			Username: "ops@contoso.onmicrosoft.com",
			Secret:   "  " + pkcs1PEM(key) + "\n",
		},
		HTTP:      srv.Client(),
		Authority: srv.URL,
		Now:       func() time.Time { return now },
	}

	tok, err := ts.Token(context.Background())
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	if tok != "cert-tok" {
		t.Fatalf("tok = %q", tok)
	}

	mu.Lock()
	got := form
	jwt1 := lastJWT
	mu.Unlock()
	if got["grant_type"] != "client_credentials" {
		t.Fatalf("grant_type = %q", got["grant_type"])
	}
	if got["client_assertion_type"] != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
		t.Fatalf("client_assertion_type = %q", got["client_assertion_type"])
	}
	if got["client_secret"] != "" {
		t.Fatalf("client_secret should not be set")
	}
	a := verifyAssertion(t, jwt1, &key.PublicKey, audience, clientID, now)
	if a.header["x5t"] != "" {
		t.Fatalf("unexpected x5t without certificate block: %q", a.header["x5t"])
	}

	// A fresh assertion must have a unique jti.
	ts.Invalidate()
	if _, err := ts.Token(context.Background()); err != nil {
		t.Fatalf("second Token: %v", err)
	}
	mu.Lock()
	jwt2 := lastJWT
	mu.Unlock()
	if jwt2 == jwt1 {
		t.Fatal("client assertion jti was reused")
	}
	verifyAssertion(t, jwt2, &key.PublicKey, audience, clientID, now)

	// PKCS#8 PEM with a bundled certificate sets x5t.
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	ts.Creds.Secret = pkcs8PEM(t, key) + "\n" + string(certPEM)
	ts.Invalidate()
	if _, err := ts.Token(context.Background()); err != nil {
		t.Fatalf("PKCS#8 Token: %v", err)
	}
	mu.Lock()
	jwt3 := lastJWT
	mu.Unlock()
	a3 := verifyAssertion(t, jwt3, &key.PublicKey, audience, clientID, now)
	if a3.header["x5t"] == "" {
		t.Fatal("expected x5t header when PEM contains a certificate")
	}
}

func TestTokenSourceClientCertificateInvalidPEM(t *testing.T) {
	// Generate a 1024-bit key to check the minimum size rejection.
	k1024, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tests := []struct {
		name   string
		secret string
	}{
		{"not pem", "not a pem key"},
		{"ec key not rsa", "-----BEGIN EC PRIVATE KEY-----\nMF8CAQEE\n-----END EC PRIVATE KEY-----"},
		{"too small", pkcs1PEM(k1024)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := &graph.TokenSource{
				Creds: graph.Credentials{
					Mode:     graph.AuthClientCertificate,
					Tenant:   "contoso.onmicrosoft.com",
					ClientID: "11111111-2222-3333-4444-555555555555",
					Secret:   tc.secret,
				},
			}
			_, err := ts.Token(context.Background())
			var ae *graph.AuthError
			if !errors.As(err, &ae) || ae.Code != "invalid_pem" {
				t.Fatalf("Token = %v, want AuthError invalid_pem", err)
			}
		})
	}
}
