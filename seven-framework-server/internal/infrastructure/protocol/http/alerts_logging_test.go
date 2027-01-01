package http

import (
	"testing"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"github.com/cloudwego/hertz/pkg/app"
)

func TestAlertAudienceExcludedFromRequestLogs(t *testing.T) {
	for _, path := range []string{"/api/observability/alerts", "/custom/api/observability/authorization/alerts/"} {
		c := app.NewContext(0)
		c.Request.SetRequestURI(path)
		c.Request.Header.SetMethod("POST")
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.SetBodyString(`{"action":{"escalation":{"email":{"targets":["sample@example.invalid"]}}}}`)
		if buildRequestPayload(c, config.RequestLoggingConfig{Enabled: true, MaxBodyBytes: 1024}) != nil {
			t.Fatal("alert recipients logged")
		}
	}
}
