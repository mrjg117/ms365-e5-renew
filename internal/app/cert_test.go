package app_test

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
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/zhdsmy/ms365-e5-renew/internal/app"
	"github.com/zhdsmy/ms365-e5-renew/internal/graph"
)

func certTestKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}))
	return key, pemKey
}

func TestClientCertAccountAddRestartAndRotate(t *testing.T) {
	key, pemKey := certTestKey(t)
	var (
		mu      sync.Mutex
		pub     = &key.PublicKey
		paths   []string
		lastJWT string
	)
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		assertion := r.PostForm.Get("client_assertion")
		parts := strings.Split(assertion, ".")
		if r.PostForm.Get("grant_type") != "client_credentials" ||
			r.PostForm.Get("client_assertion_type") != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" ||
			len(parts) != 3 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_client", "error_codes": []int{700025}})
			return
		}
		sig, err := base64.RawURLEncoding.DecodeString(parts[2])
		if err != nil {
			t.Errorf("decode sig: %v", err)
			return
		}
		mu.Lock()
		expected := pub
		mu.Unlock()
		digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(expected, crypto.SHA256, digest[:], sig); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_client", "error_codes": []int{700025}})
			return
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		lastJWT = assertion
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
	}))
	defer authority.Close()

	cfg := makeEmptyTestConfig(t, "UTC")
	opts := app.Options{Authority: authority.URL}
	svc := newAccountsService(t, cfg, opts)

	sum, err := svc.AddAccount(context.Background(), app.AccountInput{
		Name: "cert", Auth: string(graph.AuthClientCertificate),
		Username: "ops@fabrikam.onmicrosoft.com", ClientID: testClientID,
		Secret: seal(t, svc, "cert", "  "+pemKey+"\n"),
	})
	if err != nil {
		t.Fatalf("AddAccount client_cert: %v", err)
	}
	if sum.Auth != "client_cert" || sum.State != app.StateIdle {
		t.Fatalf("summary = %+v", sum)
	}
	mu.Lock()
	path := paths[len(paths)-1]
	firstJWT := lastJWT
	mu.Unlock()
	if path != "/fabrikam.onmicrosoft.com/oauth2/v2.0/token" {
		t.Fatalf("token path = %q", path)
	}

	// PEM private key is never written in plaintext.
	for _, p := range []string{cfg.Database, cfg.Database + "-wal", cfg.Database + "-shm"} {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if strings.Contains(string(raw), "BEGIN RSA PRIVATE KEY") {
			t.Fatalf("%s contains plaintext PEM", p)
		}
	}

	// Rejects an invalid PEM without saving.
	_, err = svc.UpdateAccount(context.Background(), "cert", app.AccountUpdate{
		Secret: seal(t, svc, "cert", "not a pem"),
	})
	var sie *app.SignInError
	if !errors.As(err, &sie) || !sie.Rejected || sie.Code != "invalid_pem" {
		t.Fatalf("UpdateAccount invalid PEM: %v", err)
	}

	// Credential rotation with a fresh key works.
	newKey, newPEM := certTestKey(t)
	mu.Lock()
	pub = &newKey.PublicKey
	mu.Unlock()
	if _, err := svc.UpdateAccount(context.Background(), "cert", app.AccountUpdate{
		Secret: seal(t, svc, "cert", newPEM),
	}); err != nil {
		t.Fatalf("UpdateAccount rotate PEM: %v", err)
	}
	mu.Lock()
	rotatedJWT := lastJWT
	mu.Unlock()
	if rotatedJWT == firstJWT {
		t.Fatal("rotated assertion did not change")
	}

	// Survives a restart with the same encryption key.
	svc2 := newAccountsService(t, cfg, opts)
	if ov := svc2.Overview(); len(ov.Accounts) != 1 || ov.Accounts[0].Auth != "client_cert" {
		t.Fatalf("after restart: %+v", ov.Accounts)
	}
}
