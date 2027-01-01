package application

import (
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/facade"
)

func TestGitHubOwnerBindingAndReturn(t *testing.T) {
	f := newServiceFixture(t)
	f.repo.providers["github"] = activeProvider("github")
	f.driver.profile = domain.ExternalProfile{Subject: "github-12345", Login: "demo", Email: "test@example.invalid", EmailVerified: true}
	req := facade.StartExternalLoginRequest{ProviderCode: "github", BindUserID: 101, RedirectAfterLogin: "/admin/github"}
	start, e := f.service.StartExternalLogin(t.Context(), req)
	if e != nil {
		t.Fatal(e)
	}
	callback := facade.CompleteExternalCallbackRequest{ProviderCode: "github", Code: "test", State: start.StateID}
	done, e := f.service.CompleteExternalCallback(t.Context(), callback)
	if e != nil || done.UserID != 101 || done.RedirectURL != "/admin/github" || !done.Authenticated {
		t.Fatal("binding", e)
	}
	if _, e = f.service.CompleteExternalCallback(t.Context(), callback); e == nil {
		t.Fatal("accepted repeated state")
	}
	if len(f.repo.identities) != 1 || len(f.repo.tokens) != 1 {
		t.Fatal("binding missing")
	}
}
