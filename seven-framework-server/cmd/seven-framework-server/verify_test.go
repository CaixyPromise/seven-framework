package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/cachepolicy"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
)

func TestVerifyRejectsIncompleteLogin(t *testing.T) {
	for _, body := range []string{`{"code":0,"data":{}}`, `{"code":400,"data":{"loginTransactionId":"invalid"}}`, `{"code":0,"data":{"loginTransactionId":"missing-context"}}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		probe := deploymentProbe{client: server.Client(), base: server.URL}
		if err := probe.login(context.Background(), "https://example.org/oidc/callback/authorization-console"); err == nil {
			t.Error("incomplete login accepted")
		}
		server.Close()
	}
}

func TestVerifyChecksQueueEvenWithHealthyCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dict-client/gender" {
			fmt.Fprint(w, `{"code":0,"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{"status":"ok","cache":{"governance":{"enabled":true,"state":"healthy","readTrusted":true,"dirtyClasses":0}}}}`)
	}))
	defer server.Close()
	probe := deploymentProbe{client: server.Client(), base: server.URL}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tasks := outbox.NewStore(sqlx.NewDb(db, "mysql"))
	for _, pending := range []bool{true, false} {
		mock.ExpectQuery("SELECT EXISTS.*status <> 'DONE'").WithArgs(cachepolicy.CacheGovernanceOutboxOwner, cachepolicy.StorageScopeSystemGlobal).WillReturnRows(sqlmock.NewRows([]string{"found"}).AddRow(pending))
		if err := probe.cache(context.Background(), true, tasks); (err != nil) != pending {
			t.Fatalf("pending=%t error=%v", pending, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
