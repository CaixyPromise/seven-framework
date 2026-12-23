package smoke

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fields = map[string]any

type session struct {
	t                         *testing.T
	api, device, token, setup string
}

func verifyAccounts(t *testing.T, api string) {
	setup := session{t: t, api: api, device: rand.Text()}
	status := setup.call("/setup/status", nil)
	setup.setup = setup.required(status, "setupToken")
	ownerPassword := "Aa1!" + rand.Text()[:12]
	memberPassword := "Bb2!" + rand.Text()[:12]
	owner := setup.call("/setup/owner", fields{
		"username": "smokeowner", "nickname": "Owner", "password": ownerPassword, "confirmPassword": ownerPassword,
	})
	ownerID := setup.required(owner, "id")
	t.Log("owner initialized")

	admin := session{t: t, api: api, device: rand.Text()}
	admin.login("smokeowner", ownerPassword)
	if admin.identity("smokeowner") != ownerID {
		t.Fatal("owner ID changed after login")
	}
	t.Log("owner signed in")
	admin.call("/user/create", fields{
		"username": "smokemember", "nickname": "Member", "password": memberPassword, "userGender": 2,
	})
	t.Log("second user created without email")

	member := session{t: t, api: api, device: rand.Text()}
	member.login("smokemember", memberPassword)
	if member.identity("smokemember") == ownerID || admin.identity("smokeowner") != ownerID {
		t.Fatal("expected distinct identities and a stable owner session")
	}
	t.Log("second user signed in, both sessions retain their own identity")
}

func (s session) identity(username string) string {
	me := s.call("/auth/me", nil)
	if me["username"] != username {
		s.t.Fatalf("wrong account returned by /auth/me for %s", username)
	}
	return s.required(me, "id")
}

// Follow the console's authorization code flow with a separate device and
// access token for each login. Never reuse the owner's bootstrap token.
func (s *session) login(username, password string) {
	const client = "authorization-console"
	const redirect = "http://127.0.0.1:5291/oidc/callback/authorization-console"
	state, verifier := rand.Text(), rand.Text()+rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {client}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {"openid"},
		"state": {state}, "nonce": {rand.Text()}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "prompt": {"login"},
	}
	auth := s.call("/sso/oauth2/authorize/login?"+query.Encode(), nil)
	tx := s.required(auth, "loginTransactionId")
	options := s.call("/platform/public/login-options?"+url.Values{"clientId": {client}, "loginTransactionId": {tx}}.Encode(), nil)
	payload := fields{"loginTransactionId": tx, "loginContextId": s.required(options, "loginContextId"), "userAccount": username}
	if s.call("/login/password/state", payload)["canPasswordLogin"] != true {
		s.t.Fatalf("password login unavailable for %s", username)
	}
	payload["password"] = password
	result := s.call("/login/password", payload)
	if result["authenticated"] != true {
		s.t.Fatalf("password login failed for %s", username)
	}
	callback, err := url.Parse(s.required(result, "redirectUrl"))
	if err != nil || callback.Query().Get("state") != state || callback.Query().Get("code") == "" {
		s.t.Fatal("invalid authorization callback")
	}
	tokens := s.call("/sso/oauth2/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {client}, "redirect_uri": {redirect},
		"code": {callback.Query().Get("code")}, "code_verifier": {verifier},
	})
	s.token = s.required(tokens, "access_token")
}

func (s session) required(data fields, key string) string {
	s.t.Helper()
	value, ok := data[key].(string)
	if !ok || value == "" {
		s.t.Fatalf("missing response field %s", key)
	}
	return value
}

func (s session) call(path string, input any) fields {
	s.t.Helper()
	method, contentType := http.MethodGet, "application/json"
	var body []byte
	switch v := input.(type) {
	case url.Values:
		method, contentType, body = http.MethodPost, "application/x-www-form-urlencoded", []byte(v.Encode())
	case fields:
		method = http.MethodPost
		var err error
		body, err = json.Marshal(v)
		check(s.t, err)
	}
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.api+path, bytes.NewReader(body))
	check(s.t, err)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Origin", "http://127.0.0.1:5177")
	req.Header.Set("X-Device-Id", s.device)
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	if s.setup != "" {
		req.Header.Set("X-Setup-Token", s.setup)
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	check(s.t, err)
	defer resp.Body.Close()
	var result fields
	decoder := json.NewDecoder(resp.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil || resp.StatusCode != http.StatusOK {
		s.t.Fatalf("%s: HTTP %d, decode error %v, code %v", req.URL.Path, resp.StatusCode, err, result["code"])
	}
	if strings.HasSuffix(path, "/oauth2/token") {
		return result
	}
	if result["code"] != json.Number("0") {
		s.t.Fatalf("%s: application code %v", req.URL.Path, result["code"])
	}
	if path == "/user/create" && result["data"] != true {
		s.t.Fatal("create user did not return success")
	}
	data, _ := result["data"].(map[string]any)
	return data
}
