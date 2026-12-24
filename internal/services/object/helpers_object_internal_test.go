package object

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRetrieveS3EndpointProfileFromMeta tests that retrieveS3Endpoint
// resolves the S3 endpoint from the scw profile (via the scw client) when
// called through NewS3ClientFromMeta's code path (m == nil, metaStruct != nil).
func TestRetrieveS3EndpointProfileFromMeta(t *testing.T) {
	for _, env := range []string{
		scw.ScwS3EndpointEnv,
		scw.ScwAccessKeyEnv,
		scw.ScwSecretKeyEnv,
		scw.ScwDefaultProjectIDEnv,
		scw.ScwDefaultOrganizationIDEnv,
		scw.ScwDefaultRegionEnv,
		scw.ScwDefaultZoneEnv,
		"SCW_CONFIG_PATH",
	} {
		t.Setenv(env, "")
	}

	profileEndpoint := "https://profile-s3.example.com"

	profile := &scw.Profile{
		AccessKey:     new("SCWXXXXXXXXXXXXXXXXX"),
		SecretKey:     new("866f4a9a-d058-4d3c-a39f-86930849ccc0"),
		DefaultRegion: new(scw.RegionFrPar.String()),
		DefaultZone:   new(scw.ZoneFrPar1.String()),
		S3Endpoint:    new(profileEndpoint),
	}

	m, err := meta.NewMetaFromProfile(t.Context(), profile, nil, nil, nil, "test", nil)
	require.NoError(t, err)

	// Simulate the NewS3ClientFromMeta call path: metaStruct=m, d=nil, m=nil
	endpoint, err := retrieveS3Endpoint(t.Context(), m, nil, nil, scw.RegionFrPar.String())
	require.NoError(t, err)

	assert.Equal(t, profileEndpoint, endpoint)
}

func TestEmptyBucketCountsAllDeletedObjects(t *testing.T) {
	const objectCount = 50

	var listCalls atomic.Int32

	var deleted atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted.Add(1)
			w.WriteHeader(http.StatusNoContent)

			return
		}

		w.Header().Set("Content-Type", "application/xml")

		if listCalls.Add(1) > 1 {
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><ListVersionsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"></ListVersionsResult>`))

			return
		}

		var body strings.Builder

		body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListVersionsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)

		for i := range objectCount {
			fmt.Fprintf(&body, `<Version><Key>obj-%d</Key><VersionId>v%d</VersionId><IsLatest>true</IsLatest><LastModified>2024-01-01T00:00:00.000Z</LastModified><ETag>etag</ETag><Size>1</Size><StorageClass>STANDARD</StorageClass></Version>`, i, i)
		}

		body.WriteString(`</ListVersionsResult>`)
		_, _ = w.Write([]byte(body.String()))
	}))
	defer srv.Close()

	s3Client, err := newS3Client(t.Context(), "fr-par", "SCWXXXXXXXXXXXXXXXXX", "secret-key", srv.URL, true, &http.Client{})
	require.NoError(t, err)

	n, err := emptyBucket(t.Context(), s3Client, "test-bucket", false)
	require.NoError(t, err)
	assert.Equal(t, int64(objectCount), n)
	assert.Equal(t, int32(objectCount), deleted.Load())
}
