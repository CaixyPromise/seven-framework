package features

import (
	"reflect"
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

func TestResolveFeatureMatrix(t *testing.T) {
	tests := []struct {
		name   string
		mode   config.PlatformMode
		docker bool
		want   []string
	}{
		{name: "local", want: []string{}},
		{name: "local docker", docker: true, want: []string{"docker.admin"}},
		{name: "hub", mode: config.PlatformModeHub, want: []string{"federation.hub", "platform.control"}},
		{name: "hub docker", mode: config.PlatformModeHub, docker: true, want: []string{"docker.admin", "federation.hub", "platform.control"}},
		{name: "node", mode: config.PlatformModeNode, want: []string{"federation.node"}},
		{name: "node docker", mode: config.PlatformModeNode, docker: true, want: []string{"docker.admin", "federation.node"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(config.Config{
				Platform: config.PlatformConfig{Mode: tc.mode},
				Docker:   config.DockerConfig{Enabled: tc.docker},
			}).EnabledCodes()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("enabled codes=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestKnown(t *testing.T) {
	for _, code := range []Code{PlatformControl, FederationHub, FederationNode, DockerAdmin, ExternalLogin, File, Observability, CacheGovernance, CacheGlobalRefresh} {
		if !Known(code) {
			t.Fatalf("expected known feature code %q", code)
		}
	}
	if Known("future.capability") {
		t.Fatal("unknown feature code must not be accepted")
	}
}

func TestWithoutReturnsIndependentSet(t *testing.T) {
	original := Set{PlatformControl: {}, DockerAdmin: {}}
	effective := original.Without(DockerAdmin)
	if effective.Enabled(DockerAdmin) || !effective.Enabled(PlatformControl) {
		t.Fatalf("effective set=%v", effective)
	}
	if !original.Enabled(DockerAdmin) {
		t.Fatalf("original set was mutated: %v", original)
	}
}

func TestExternalLoginMatchesModuleConfiguration(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := config.Config{ExternalLogin: config.ExternalLoginConfig{Enabled: enabled}}
		if got := Resolve(cfg).Enabled(ExternalLogin); got != enabled {
			t.Fatalf("external.login=%t, externalLogin.enabled=%t", got, enabled)
		}
	}
}

func TestOptionalModulesResolveIndependently(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		var cfg config.Config
		cfg.File.Enabled = mask&1 != 0
		cfg.Observability.Enabled = mask&2 != 0
		cfg.Cache.Governance.Enabled = mask&4 != 0
		cfg.Cache.Governance.GlobalRefreshEnabled = mask&8 != 0
		got := Resolve(cfg)
		if got.Enabled(CacheGlobalRefresh) != (cfg.Cache.Governance.Enabled && cfg.Cache.Governance.GlobalRefreshEnabled) {
			t.Fatalf("refresh mask=%d enabled=%v", mask, got.EnabledCodes())
		}
		if got.Enabled(File) != cfg.File.Enabled || got.Enabled(Observability) != cfg.Observability.Enabled || got.Enabled(CacheGovernance) != cfg.Cache.Governance.Enabled {
			t.Fatalf("mask=%d enabled=%v", mask, got.EnabledCodes())
		}
	}
}
