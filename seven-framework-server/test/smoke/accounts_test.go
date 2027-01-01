package smoke

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/pquerna/otp/totp"
)

type fields = map[string]any

type session struct {
	t                                 *testing.T
	api, origin, device, token, setup string
	audit                             store.SQLX
}

func verifyAccounts(t *testing.T, api, origin, identity, driver, dsn string) {
	setup := session{t: t, api: api, origin: origin, device: rand.Text()}
	for key, want := range map[string]string{"title": "Seven Framework", "shortTitle": "Seven", "themePrimaryColor": "blue"} {
		item := setup.call("/config-client/SEVEN_FRONTEND_METADATA."+key, nil)
		if item["value"] != want {
			t.Fatalf("unexpected default for %s: %v", key, item["value"])
		}
	}
	t.Log("public title, short title and theme defaults verified")
	checkIdentity := func(status fields) {
		t.Helper()
		version, commit := setup.required(status, "appVersion"), setup.required(status, "appCommit")
		if !strings.Contains(identity, " version="+version+" commit="+commit+" ") {
			t.Fatalf("setup version=%s commit=%s disagrees with %s", version, commit, identity)
		}
	}
	status := setup.call("/setup/status", nil)
	checkIdentity(status)
	setup.setup = setup.required(status, "setupToken")
	ownerPassword := "Aa1!" + rand.Text()[:12]
	memberPassword := "Bb2!" + rand.Text()[:12]
	owner := setup.call("/setup/owner", fields{
		"username": "smokeowner", "nickname": "Owner", "password": ownerPassword, "confirmPassword": ownerPassword,
	})
	ownerID := setup.required(owner, "id")
	checkIdentity(setup.call("/setup/status", nil))
	t.Log("owner initialized, setup identity verified before and after:", identity)

	admin := session{t: t, api: api, origin: origin, device: rand.Text(), audit: smokeAuditDB(t, driver, dsn)}
	admin.login("smokeowner", ownerPassword)
	if admin.identity("smokeowner") != ownerID {
		t.Fatal("owner ID changed after login")
	}
	if admin.required(admin.call("/auth/me", nil), "primaryOrgId") == "0" {
		t.Fatal("owner has no primary organization")
	}
	t.Log("owner signed in with a primary organization")
	create := fields{
		"username": "smokemember", "nickname": "Member", "password": memberPassword, "userGender": 2,
	}
	admin.verifyAuditUnavailable(create)
	admin.verifyAuditRollback(create)
	admin.verifyAuditedCreation(create)
	admin.verifyAuditRecovery()
	t.Log("second user created without email")

	member := session{t: t, api: api, origin: origin, device: rand.Text()}
	member.login("smokemember", memberPassword)
	memberID := member.identity("smokemember")
	if memberID == ownerID || admin.identity("smokeowner") != ownerID {
		t.Fatal("expected distinct identities and a stable owner session")
	}
	t.Log("second user signed in, both sessions retain their own identity")
	const path = "/system/role/list"
	admin.call(path, nil)
	member.expect(path, nil, apperrors.CodeForbidden, nil)
	secret := admin.bindOTP(ownerPassword)
	admin.changePermission("grant", memberID, secret)
	member.call(path, nil)
	admin.changePermission("revoke", memberID, secret)
	member.expect(path, nil, apperrors.CodeForbidden, nil)
	if member.identity("smokemember") != memberID {
		t.Fatal("member session changed during permission checks")
	}
	t.Log("role list denied, granted and revoked in the same member session")
	t.Log("user and permission audits appended once before response, sensitive values excluded")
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
	redirect := s.origin + "/oidc/callback/authorization-console"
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
	return s.expect(path, input, 0, nil)
}

func (s session) expect(path string, input any, code int, headers map[string]string) fields {
	s.t.Helper()
	data, _ := s.request(path, input, code, headers).(fields)
	return data
}

type putFields map[string]any

func (s session) request(path string, input any, code int, headers map[string]string) any {
	s.t.Helper()
	method, contentType := http.MethodGet, "application/json"
	var body []byte
	switch v := input.(type) {
	case url.Values:
		method, contentType, body = http.MethodPost, "application/x-www-form-urlencoded", []byte(v.Encode())
	case fields, putFields:
		method = http.MethodPost
		if _, ok := v.(putFields); ok {
			method = http.MethodPut
		}
		var err error
		body, err = json.Marshal(v)
		check(s.t, err)
	}
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.api+path, bytes.NewReader(body))
	check(s.t, err)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Origin", s.origin)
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
	wantHTTP := http.StatusOK
	if code == apperrors.CodeServiceUnavailable {
		wantHTTP = http.StatusServiceUnavailable
	}
	if err := decoder.Decode(&result); err != nil || resp.StatusCode != wantHTTP {
		s.t.Fatalf("%s: HTTP %d, want %d, decode error %v, code %v", req.URL.Path, resp.StatusCode, wantHTTP, err, result["code"])
	}
	if strings.HasSuffix(path, "/oauth2/token") {
		return result
	}
	if result["code"] != json.Number(strconv.Itoa(code)) {
		s.t.Fatalf("%s: application code %v, want %d (%v)", req.URL.Path, result["code"], code, result["message"])
	}
	if path == "/user/create" && code == 0 && result["data"] != true {
		s.t.Fatal("create user did not return success")
	}
	return result["data"]
}

// Enroll only the throwaway owner through the same password and OTP steps as the console.
func (s session) bindOTP(password string) string {
	challenge := s.call("/v1/mfa/challenges/start", fields{"businessAction": "MFA_OTP_BIND", "flowNonce": rand.Text()})
	path := "/v1/challenges/" + s.required(challenge, "challengeIdentifier")
	s.call(path+"/respond", fields{"stepIdentifier": s.required(challenge, "recommendedStepIdentifier"), "payload": fields{"userAccount": "smokeowner", "password": password}})
	challenge = s.call(path, nil)
	step := s.otpStep(challenge)
	hints, _ := step["userInterfaceHints"].(map[string]any)
	secret := s.required(hints, "secret")
	result := s.respondOTP(challenge, secret)
	codes, _ := result["recoveryCodes"].([]any)
	if len(codes) == 0 {
		s.t.Fatal("OTP enrollment did not return recovery codes")
	}
	replay := s.call(path+"/respond", fields{
		"stepIdentifier": s.required(step, "stepIdentifier"),
		"payload":        fields{"oneTimePassword": "unused"},
	})
	if _, exposed := replay["recoveryCodes"]; exposed {
		s.t.Fatal("completed enrollment returned recovery codes twice")
	}
	s.t.Log("recovery codes issued once after enrollment")
	return secret
}

func (s session) otpStep(challenge fields) fields {
	steps, _ := challenge["steps"].([]any)
	for _, raw := range steps {
		step, _ := raw.(map[string]any)
		if step["challengeType"] == "TIME_BASED_ONE_TIME_PASSWORD" {
			return step
		}
	}
	s.t.Fatal("no OTP step in challenge")
	return nil
}

func (s session) respondOTP(challenge fields, secret string) fields {
	code, err := totp.GenerateCode(secret, time.Now())
	check(s.t, err)
	result := s.call("/v1/challenges/"+s.required(challenge, "challengeIdentifier")+"/respond", fields{
		"stepIdentifier": s.required(s.otpStep(challenge), "stepIdentifier"),
		"payload":        fields{"oneTimePassword": code},
	})
	return result
}

func (s session) changePermission(action, memberID, secret string) {
	path := "/admin/temp-permission/" + action
	payload := fields{"userId": memberID, "permissionCode": "system:role:list", "reason": "smoke test"}
	challenge := s.audited(path, payload, apperrors.CodeChallengeRequired, nil)
	s.audited(path, payload, 0, map[string]string{
		"Proof-Token": s.required(s.respondOTP(challenge, secret), "proofToken"),
		"Flow-Nonce":  s.required(challenge, "flowNonce"),
	})
}
