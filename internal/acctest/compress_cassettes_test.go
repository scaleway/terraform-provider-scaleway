package acctest_test

import (
	"testing"

	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func TestAccCassettes_IsCompressed(t *testing.T) {
	paths, err := getTestFiles(false)
	require.NoError(t, err)

	var g errgroup.Group

	for path := range paths {
		g.Go(func() error {
			var (
				report         acctest.CompressReport
				errCompression error
			)

			report, errCompression = acctest.CompressCassetteV4(path, false)

			require.NoError(t, errCompression)
			require.Zero(t, report.SkippedInteraction, "Issue with cassette: %s", report.Path)

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		t.Errorf("error: %s", err)
	}
}

func TestAccCassettes_Compress(t *testing.T) {
	// This test rewrites every cassette in place. Running it in replay mode races with
	// the other packages' tests reading those cassettes concurrently (the write is not
	// atomic), which makes them fail with "requested interaction not found".
	// TestAccCassettes_IsCompressed already checks compression without writing.
	if !*acctest.UpdateCassettes {
		t.Skip("Skipping cassette compression: only runs when recording cassettes")
	}

	paths, err := getTestFiles(false)
	require.NoError(t, err)

	var g errgroup.Group

	for path := range paths {
		g.Go(func() error {
			var (
				report         acctest.CompressReport
				errCompression error
			)

			report, errCompression = acctest.CompressCassetteV4(path, true)

			require.NoError(t, errCompression)
			require.Zero(t, report.SkippedInteraction, "Issue with cassette: %s", report.Path)

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		t.Errorf("error: %s", err)
	}
}
