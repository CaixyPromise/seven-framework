package drivers

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// NewGrantChecker checks login grants only against the provider's own profile endpoint.
func NewGrantChecker(client *http.Client) func(context.Context, string, string) (bool, error) {
	return func(ctx context.Context, provider, token string) (bool, error) {
		endpoint := ""
		switch provider {
		case "github":
			endpoint = githubProfileEndpoint
		case "google":
			endpoint = "https://openidconnect.googleapis.com/v1/userinfo"
		default:
			return false, fmt.Errorf("unsupported provider")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		switch resp.StatusCode {
		case http.StatusOK:
			return true, nil
		case http.StatusUnauthorized:
			return false, nil
		default:
			return false, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
		}
	}
}
