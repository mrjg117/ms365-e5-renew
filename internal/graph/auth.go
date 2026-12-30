package graph

import (
	"context"
	"crypto"
	cryptorand "crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// AuthMode selects how an account obtains its token.
type AuthMode string

const (
	// AuthPassword signs in as the user (OAuth2 resource owner password
	// grant) and calls /me/... with delegated permissions.
	AuthPassword AuthMode = "password"
	// AuthClientSecret signs in as the application (client credentials) and
	// calls /users/<username>/... with application permissions.
	AuthClientSecret AuthMode = "client_secret"
	// AuthClientCertificate signs in as the application with a PEM RSA
	// private key (client assertion / private_key_jwt) and calls
	// /users/<username>/... with application permissions.
	AuthClientCertificate AuthMode = "client_cert"
)

// DefaultAuthority is the Microsoft identity platform host.
const DefaultAuthority = "https://login.microsoftonline.com"

const (
	graphScope          = "https://graph.microsoft.com/.default"
	clientAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	assertionLifetime   = 5 * time.Minute
)

// Credentials identify one account. Secret is the password, client secret, or
// PEM-encoded RSA private key (for AuthClientCertificate).
type Credentials struct {
	Mode     AuthMode
	Tenant   string
	ClientID string
	Username string
	Secret   string
}

// AuthError is a sign-in failure that does not fix itself, such as a wrong
// password or a missing consent. The account is paused when it occurs.
type AuthError struct {
	Code   string
	Reason string
}

func (e *AuthError) Error() string { return e.Code + ": " + e.Reason }

// TokenHTTPError reports a non-200 response from the token endpoint that is
// not a permanent AuthError (such as 5xx, 429, or an unmapped OAuth error).
type TokenHTTPError struct {
	Status     int
	OAuthError string
}

// Unavailable reports whether the token endpoint failed with 5xx or 429.
func (e *TokenHTTPError) Unavailable() bool {
	return e.Status >= 500 || e.Status == http.StatusTooManyRequests
}

func (e *TokenHTTPError) Error() string {
	if e.Unavailable() {
		return fmt.Sprintf("Sign-in service temporarily unavailable (HTTP %d)", e.Status)
	}
	if e.OAuthError != "" {
		return fmt.Sprintf("Sign-in endpoint returned an error (HTTP %d, %s)", e.Status, e.OAuthError)
	}
	return fmt.Sprintf("Sign-in endpoint returned an error (HTTP %d)", e.Status)
}

// permanentCodes maps AADSTS codes to their English fallback reasons.
var permanentCodes = map[int]string{
	50005:   "Conditional Access blocked sign-in on this platform",
	50034:   "Account does not exist in this tenant",
	50053:   "Account is locked",
	50055:   "Password has expired and must be changed",
	50057:   "Account is disabled",
	50076:   "Multi-factor authentication (MFA) is required for sign-in",
	50079:   "Multi-factor authentication (MFA) registration is required",
	50126:   "Incorrect username or password",
	50196:   "Too many sign-in requests; temporarily blocked",
	53003:   "Blocked by Conditional Access policy",
	65001:   "App lacks permission grant (admin consent required)",
	90002:   "Tenant not found",
	700016:  "App not found in this tenant",
	7000112: "Application is disabled",
	7000215: "Incorrect client secret",
	7000218: `App has not enabled "Allow public client flows"`,
	7000222: "Client secret has expired",
	700024:  "Client assertion is not within its valid time range",
	700025:  "Client assertion is not signed with the expected certificate",
	700027:  "Certificate used to sign client assertion is invalid or expired",
}

// TokenSource fetches and caches an access token for one account.
type TokenSource struct {
	Creds     Credentials
	HTTP      *http.Client
	Authority string
	Now       func() time.Time

	mu          sync.Mutex
	value       string
	expires     time.Time
	refreshErr  *AuthError
	failedToken string
}

func (s *TokenSource) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Invalidate drops the cached token and clears any sticky mid-round refresh error.
func (s *TokenSource) Invalidate() {
	s.mu.Lock()
	s.value = ""
	s.expires = time.Time{}
	s.refreshErr = nil
	s.failedToken = ""
	s.mu.Unlock()
}

// ResetRefreshError clears a sticky mid-round refresh AuthError so the next
// round can attempt sign-in again.
func (s *TokenSource) ResetRefreshError() {
	s.mu.Lock()
	s.refreshErr = nil
	s.failedToken = ""
	s.mu.Unlock()
}

// InvalidateIf drops the cached token only if it matches token, avoiding
// redundant refreshes when concurrent requests observe the same 401.
func (s *TokenSource) InvalidateIf(token string) {
	s.mu.Lock()
	if s.value == token {
		s.value = ""
		s.expires = time.Time{}
	}
	s.mu.Unlock()
}

// Token returns a cached token or signs in again. It returns *AuthError for
// permanent failures and a plain error for transient ones.
func (s *TokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refreshErr != nil {
		return "", s.refreshErr
	}
	if s.value != "" && s.expires.Sub(s.now()) > 5*time.Minute {
		return s.value, nil
	}
	return s.fetchLocked(ctx)
}

// Refresh replaces failedToken after a 401 response. Concurrent callers that
// observed the same failedToken reuse either the freshly obtained token or the
// permanent *AuthError without issuing duplicate sign-in requests.
func (s *TokenSource) Refresh(ctx context.Context, failedToken string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refreshErr != nil && (failedToken == "" || s.failedToken == failedToken) {
		return "", s.refreshErr
	}
	if s.value != "" && s.value != failedToken && s.expires.Sub(s.now()) > 5*time.Minute {
		return s.value, nil
	}
	if s.value == failedToken {
		s.value = ""
		s.expires = time.Time{}
	}
	tok, err := s.fetchLocked(ctx)
	if err != nil {
		if ae, ok := err.(*AuthError); ok {
			s.refreshErr = ae
			s.failedToken = failedToken
		}
		return "", err
	}
	s.refreshErr = nil
	s.failedToken = ""
	return tok, nil
}

func (s *TokenSource) fetchLocked(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	authority := s.Authority
	if authority == "" {
		authority = DefaultAuthority
	}
	endpoint := authority + "/" + url.PathEscape(s.Creds.Tenant) + "/oauth2/v2.0/token"
	form := url.Values{"client_id": {s.Creds.ClientID}, "scope": {graphScope}}
	switch s.Creds.Mode {
	case AuthPassword:
		form.Set("grant_type", "password")
		form.Set("username", s.Creds.Username)
		form.Set("password", s.Creds.Secret)
	case AuthClientSecret:
		form.Set("grant_type", "client_credentials")
		form.Set("client_secret", s.Creds.Secret)
	case AuthClientCertificate:
		assertion, err := s.clientAssertion(endpoint)
		if err != nil {
			return "", err
		}
		form.Set("grant_type", "client_credentials")
		form.Set("client_assertion_type", clientAssertionType)
		form.Set("client_assertion", assertion)
	default:
		return "", fmt.Errorf("unknown auth mode %q", s.Creds.Mode)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpClient := s.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("token response: %w", err)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Codes       []int  `json:"error_codes"`
	}
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode == http.StatusOK && tr.AccessToken != "" {
		s.value = tr.AccessToken
		s.expires = s.now().Add(time.Duration(tr.ExpiresIn) * time.Second)
		return s.value, nil
	}
	return "", classifyTokenError(resp.StatusCode, tr.Error, tr.Codes)
}

// clientAssertion builds a signed RS256 JWT for Entra ID private_key_jwt
// (RFC 7523). audience is the token endpoint the assertion is sent to.
func (s *TokenSource) clientAssertion(audience string) (string, error) {
	key, x5t, err := parsePrivateKeyPEM(s.Creds.Secret)
	if err != nil {
		return "", err
	}
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if x5t != "" {
		header["x5t"] = x5t
	}
	hdr, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	var jti [16]byte
	if _, err := cryptorand.Read(jti[:]); err != nil {
		return "", fmt.Errorf("client assertion jti: %w", err)
	}
	now := s.now()
	claims := struct {
		Aud string `json:"aud"`
		Iss string `json:"iss"`
		Sub string `json:"sub"`
		Jti string `json:"jti"`
		Nbf int64  `json:"nbf"`
		Exp int64  `json:"exp"`
	}{
		Aud: audience,
		Iss: s.Creds.ClientID,
		Sub: s.Creds.ClientID,
		Jti: hex.EncodeToString(jti[:]),
		Nbf: now.Unix(),
		Exp: now.Add(assertionLifetime).Unix(),
	}
	clm, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(hdr) + "." + enc.EncodeToString(clm)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(cryptorand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign client assertion: %w", err)
	}
	return signingInput + "." + enc.EncodeToString(sig), nil
}

// uncollapsePEM rebuilds line structure when every newline was stripped (a
// single-line password input collapses a pasted PEM into one line). pem.Decode
// needs the BEGIN and END markers on their own lines, so rejoin each block.
func uncollapsePEM(raw string) string {
	if strings.Contains(raw, "\n") {
		return raw
	}
	var b strings.Builder
	for _, m := range collapsedPEM.FindAllStringSubmatch(raw, -1) {
		if m[1] != m[3] {
			continue
		}
		b.WriteString("-----BEGIN ")
		b.WriteString(m[1])
		b.WriteString("-----\n")
		b.WriteString(strings.Join(strings.Fields(m[2]), ""))
		b.WriteString("\n-----END ")
		b.WriteString(m[1])
		b.WriteString("-----\n")
	}
	if b.Len() == 0 {
		return raw
	}
	return b.String()
}

var collapsedPEM = regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]+)-----([A-Za-z0-9+/=\s]*?)-----END ([A-Z0-9 ]+)-----`)

// parsePrivateKeyPEM accepts PKCS#1 ("RSA PRIVATE KEY") or PKCS#8
// ("PRIVATE KEY") RSA keys. If the PEM also contains a CERTIFICATE block its
// SHA-1 thumbprint is returned for the optional x5t header.
func parsePrivateKeyPEM(raw string) (*rsa.PrivateKey, string, error) {
	invalid := func(reason string) (*rsa.PrivateKey, string, error) {
		return nil, "", &AuthError{Code: "invalid_pem", Reason: reason}
	}
	rest := []byte(uncollapsePEM(strings.TrimSpace(raw)))
	var key *rsa.PrivateKey
	var x5t string
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		switch block.Type {
		case "RSA PRIVATE KEY":
			k, err := x509.ParsePKCS1PrivateKey(block.Bytes)
			if err != nil {
				return invalid("Invalid RSA private key in PEM")
			}
			key = k
		case "PRIVATE KEY":
			k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return invalid("Invalid PKCS#8 private key in PEM")
			}
			rsaKey, ok := k.(*rsa.PrivateKey)
			if !ok {
				return invalid("PEM private key must be RSA (Entra requires RS256)")
			}
			key = rsaKey
		case "CERTIFICATE":
			sum := sha1.Sum(block.Bytes) //nolint:gosec // x5t is defined as a SHA-1 thumbprint
			x5t = base64.RawURLEncoding.EncodeToString(sum[:])
		}
	}
	if key == nil {
		return invalid("PEM must contain an RSA private key (RSA PRIVATE KEY or PRIVATE KEY)")
	}
	if key.N.BitLen() < 2048 {
		return invalid("RSA private key must be at least 2048 bits")
	}
	return key, x5t, nil
}

func classifyTokenError(status int, code string, codes []int) error {
	for _, c := range codes {
		if reason, ok := permanentCodes[c]; ok {
			return &AuthError{Code: fmt.Sprintf("AADSTS%d", c), Reason: reason}
		}
	}
	if status >= 500 || status == http.StatusTooManyRequests {
		return &TokenHTTPError{Status: status, OAuthError: code}
	}
	switch code {
	case "invalid_grant", "invalid_client", "unauthorized_client", "invalid_request", "consent_required":
		label := code
		if len(codes) > 0 {
			label = fmt.Sprintf("AADSTS%d", codes[0])
		}
		return &AuthError{Code: label, Reason: fmt.Sprintf("Sign-in failed (%s)", label)}
	}
	return &TokenHTTPError{Status: status, OAuthError: code}
}
