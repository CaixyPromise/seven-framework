package handler

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	authorizationfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/authorization/facade"
)

type revisionStub struct {
	authorizationfacade.AuthFacade
	seen int64
	err  error
}

func (f *revisionStub) RealtimeRevision(_ context.Context, id int64) (string, error) {
	f.seen = id
	return strings.Repeat("a", 64), f.err
}
func TestAuthorizationHintIsOptInAndFallsBackOnFailure(t *testing.T) {
	reader := &revisionStub{}
	h := &Handler{auth: reader}
	frame := func(versioned bool) string {
		b, err := json.Marshal(h.authorizationHint(t.Context(), 42, versioned))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if frame(false) != "{}" || reader.seen != 0 {
		t.Fatal("legacy stream must not load revisions")
	}
	if frame(true) != `{"authorizationRevision":"`+strings.Repeat("a", 64)+`"}` || reader.seen != 42 {
		t.Fatal("expected revision only for current user")
	}
	reader.err = errors.New("unavailable")
	if frame(true) != "{}" {
		t.Fatal("read failure must invalidate")
	}
}
