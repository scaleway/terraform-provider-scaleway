package vcr_test

import (
	"net/http"
	"testing"

	"github.com/scaleway/terraform-provider-scaleway/v2/internal/vcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/dnaeon/go-vcr.v4/pkg/cassette"
)

func TestCassetteMatcherPage(t *testing.T) {
	testCases := []struct {
		name        string
		requestURL  string
		cassetteURL string
		expectMatch bool
	}{
		{
			name:        "requested page matches cassette without page",
			requestURL:  "https://api.scaleway.com/account/v3/projects?page=1",
			cassetteURL: "https://api.scaleway.com/account/v3/projects",
			expectMatch: true,
		},
		{
			name:        "same page matches",
			requestURL:  "https://api.scaleway.com/instance/v1/zones/fr-par-1/products/servers?page=2",
			cassetteURL: "https://api.scaleway.com/instance/v1/zones/fr-par-1/products/servers?page=2",
			expectMatch: true,
		},
		{
			name:        "different pages do not match",
			requestURL:  "https://api.scaleway.com/instance/v1/zones/fr-par-1/products/servers?page=2",
			cassetteURL: "https://api.scaleway.com/instance/v1/zones/fr-par-1/products/servers?page=1",
			expectMatch: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, tc.requestURL, nil)
			require.NoError(t, err)

			matched := vcr.CassetteMatcher(req, cassette.Request{Method: http.MethodGet, URL: tc.cassetteURL})
			assert.Equal(t, tc.expectMatch, matched)
		})
	}
}
