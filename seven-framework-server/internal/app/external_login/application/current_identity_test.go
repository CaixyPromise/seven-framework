package application

import (
	"context"
	"testing"

	credential "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/credential/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/facade"
)

type fallbackCredentials struct {
	credential.UserCredentialFacade
	password bool
	passkey  bool
}

func (f fallbackCredentials) FindActivePasswordByUserID(context.Context, int64) (*credential.PasswordCredential, error) {
	if f.password {
		return &credential.PasswordCredential{PasswordHash: "fixture"}, nil
	}
	return nil, nil
}
func (f fallbackCredentials) ListActivePasskeys(context.Context, int64) ([]credential.PasskeyCredential, error) {
	if f.passkey {
		return []credential.PasskeyCredential{{}}, nil
	}
	return nil, nil
}
func TestSelfUnlink(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		owner, id                int64
		password, passkey, allow bool
	}{
		{"other owner", 102, 9001, true, false, false},
		{"wrong proof", 101, 9002, true, false, false},
		{"last method", 101, 9001, false, false, false},
		{"password", 101, 9001, true, false, true},
		{"passkey", 101, 9001, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServiceFixture(t)
			f.service.credentials = fallbackCredentials{password: tc.password, passkey: tc.passkey}
			f.repo.identitiesByID[9001] = activeIdentity(tc.owner)
			proof := validStepUpProof(StepUpActionExternalLoginIdentityStatusChange, UnlinkBinding(101, tc.id))
			err := f.service.UnlinkCurrentIdentity(context.Background(), 101, 9001, facade.TrustedSource{}, proof)
			if (err == nil) != tc.allow || (f.repo.identitiesByID[9001].Status == domain.IdentityStatusUnlinked) != tc.allow || (f.sso.revokedIdentity == 9001) != tc.allow || (f.repo.revokedIdentity == 9001) != tc.allow {
				t.Fatalf("unlink result: %v", err)
			}
		})
	}
}
