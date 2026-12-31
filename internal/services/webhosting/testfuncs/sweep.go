package webhostingtestfuncs

import (
	"errors"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	webhostingSDK "github.com/scaleway/scaleway-sdk-go/api/webhosting/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/logging"
)

func AddTestSweepers() {
	resource.AddTestSweepers("scaleway_webhosting", &resource.Sweeper{
		Name: "scaleway_webhosting",
		F:    testSweepWebhosting,
	})
}

func testSweepWebhosting(_ string) error {
	return acctest.SweepRegions(scw.AllRegions, func(scwClient *scw.Client, region scw.Region) error {
		webhsotingAPI := webhostingSDK.NewHostingAPI(scwClient)

		logging.L.Debugf("sweeper: deleting the hostings in (%s)", region)

		listHostings, err := webhsotingAPI.ListHostings(&webhostingSDK.HostingAPIListHostingsRequest{Region: region}, scw.WithAllPages())
		if err != nil {
			logging.L.Warningf("error listing hostings in (%s) in sweeper: %s", region, err)

			return nil
		}

		for _, hosting := range listHostings.Hostings {
			_, err := webhsotingAPI.DeleteHosting(&webhostingSDK.HostingAPIDeleteHostingRequest{
				HostingID: hosting.ID,
				Region:    region,
			})
			if err == nil {
				continue
			}

			// A hosting engaged in a commitment cannot be deleted before the
			// commitment period ends. Schedule its deletion at the end of the
			// commitment instead of leaking it, mirroring the resource Delete.
			if isActiveCommitmentError(err) {
				_, err = webhsotingAPI.UpdateHosting(&webhostingSDK.HostingAPIUpdateHostingRequest{
					HostingID:                    hosting.ID,
					Region:                       region,
					DeleteHostingAfterCommitment: new(true),
				})
				if err != nil {
					logging.L.Warningf("error scheduling hosting deletion after commitment in sweeper: %s", err)
				}

				continue
			}

			logging.L.Warningf("error deleting hosting in sweeper: %s", err)
		}

		return nil
	})
}

// isActiveCommitmentError reports whether err is the API error returned when
// deleting a hosting that is still engaged in a commitment period.
func isActiveCommitmentError(err error) bool {
	responseError := &scw.ResponseError{}
	if !errors.As(err, &responseError) {
		return false
	}

	return responseError.StatusCode == http.StatusBadRequest &&
		strings.Contains(responseError.Message, "commitment")
}
