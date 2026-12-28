package drivers

import (
	"context"
	"net/http"
	"testing"
)

func TestGrantRejectionRequiresUnauthorized(t *testing.T) {
	for provider, host := range map[string]string{"github": "api.github.com", "google": "openidconnect.googleapis.com"} {
		for _, status := range []int{200, 401, 403, 429, 503} {
			check := NewGrantChecker(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != host || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatal("wrong provider request")
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			})})
			ok, err := check(context.Background(), provider, "fixture")
			if ok != (status == 200) || (err == nil) != (status == 200 || status == 401) {
				t.Fatalf("%s %d: %v %v", provider, status, ok, err)
			}
		}
	}
}
