package gateway

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerifyProviderConnectionRequiresAuthenticatedStatusLookup(t *testing.T) {
	for _, tt := range []struct {
		name       string
		statusCode int
		wantError  bool
	}{
		{name: "valid server key", statusCode: http.StatusNotFound},
		{name: "invalid server key", statusCode: http.StatusUnauthorized, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			provider := NewMidtrans(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.True(t, strings.HasPrefix(req.URL.Path, "/v2/CONNECTION-CHECK-"))
				username, password, ok := req.BasicAuth()
				require.True(t, ok)
				require.Equal(t, "server-key", username)
				require.Empty(t, password)
				return &http.Response{
					StatusCode: tt.statusCode,
					Body:       http.NoBody,
					Request:    req,
				}, nil
			})})

			err := verifyProviderConnection(context.Background(), provider, Credentials{ServerKey: "server-key"}, EnvironmentSandbox)
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
