package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/cachepolicy"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

func runVerify(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("config-dir", "", "running service configuration directory")
	api := flags.String("api", "", "API base including context path (default: configured listener)")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *dir == "" {
		flags.Usage()
		return 2
	}
	cfg, err := config.Load(*dir)
	if err != nil || cfg.SSO.ConsoleCallback == "" {
		fmt.Fprintln(stderr, "check configuration and explicit sso.frontendLoginUrl")
		return 1
	}
	if *api == "" {
		*api = cfg.ExternalBaseURL()
	}
	callback, _ := url.Parse(cfg.SSO.ConsoleCallback)
	probe := deploymentProbe{
		base:   strings.TrimRight(*api, "/"),
		origin: callback.Scheme + "://" + callback.Host,
		device: rand.Text(),
		client: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := probe.login(ctx, cfg.SSO.ConsoleCallback); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, "OK console login initialization and login options")
	db, err := datasource.NewProvider(cfg.Datasource, nil)
	if err != nil || !db.Configured() {
		fmt.Fprintln(stderr, "cannot check cache tasks: database unavailable")
		return 1
	}
	defer db.Close()
	tasks := outbox.NewStore(db.SQLX())
	for {
		err = probe.cache(ctx, cfg.Cache.Governance.Enabled, tasks)
		if err == nil {
			fmt.Fprintf(stdout, "OK cache read and queue drained (governance enabled=%t)\n", cfg.Cache.Governance.Enabled)
			return 0
		}
		select {
		case <-ctx.Done():
			fmt.Fprintln(stderr, err)
			return 1
		case <-time.After(time.Second):
		}
	}
}

type deploymentProbe struct {
	base, origin, device string
	client               *http.Client
}

func (p deploymentProbe) get(ctx context.Context, path string, query url.Values, data any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return errors.New("invalid API base")
	}
	req.URL.RawQuery = query.Encode()
	req.Header.Set("X-Device-Id", p.device)
	req.Header.Set("Origin", p.origin)
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s unavailable", path)
	}
	defer resp.Body.Close()
	var body struct {
		Code *int
		Data json.RawMessage
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body) != nil {
		return fmt.Errorf("%s failed (HTTP %d)", path, resp.StatusCode)
	}
	if body.Code == nil || *body.Code != 0 || string(body.Data) == "null" || json.Unmarshal(body.Data, data) != nil {
		return fmt.Errorf("%s failed (HTTP %d)", path, resp.StatusCode)
	}
	return nil
}

func (p deploymentProbe) login(ctx context.Context, callback string) error {
	const client = "authorization-console"
	sum := sha256.Sum256([]byte(rand.Text() + rand.Text()))
	query := url.Values{
		"client_id": {client}, "redirect_uri": {callback},
		"response_type": {"code"}, "scope": {"openid"}, "prompt": {"login"},
		"state": {rand.Text()}, "nonce": {rand.Text()},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	var auth struct{ LoginTransactionID string }
	if err := p.get(ctx, "/sso/oauth2/authorize/login", query, &auth); err != nil {
		return fmt.Errorf("%w: check console callback registration", err)
	}
	if auth.LoginTransactionID == "" {
		return errors.New("missing login transaction")
	}
	var options struct{ LoginContextID string }
	if err := p.get(ctx, "/platform/public/login-options", url.Values{"clientId": {client}, "loginTransactionId": {auth.LoginTransactionID}}, &options); err != nil {
		return err
	}
	if options.LoginContextID == "" {
		return errors.New("missing login context")
	}
	return nil
}

func (p deploymentProbe) cache(ctx context.Context, enabled bool, tasks *outbox.Store) error {
	var items json.RawMessage
	if err := p.get(ctx, "/dict-client/gender", nil, &items); err != nil {
		return err
	}
	var health struct {
		Status string
		Cache  struct {
			Governance struct {
				State                string
				Enabled, ReadTrusted bool
				DirtyClasses         int
			}
		}
	}
	if err := p.get(ctx, "/healthz", nil, &health); err != nil {
		return err
	}
	g := health.Cache.Governance
	if health.Status != "ok" || g.Enabled != enabled || (!enabled && g.State != "disabled") || (enabled && (g.State != "healthy" || !g.ReadTrusted || g.DirtyClasses != 0)) {
		return errors.New("cache health or trusted read check failed")
	}
	unfinished, err := tasks.HasUnfinished(ctx, cachepolicy.CacheGovernanceOutboxOwner, cachepolicy.StorageScopeSystemGlobal)
	if err != nil {
		return errors.New("cache task query failed")
	}
	if unfinished {
		return errors.New("unfinished or dead cache tasks")
	}
	return nil
}
