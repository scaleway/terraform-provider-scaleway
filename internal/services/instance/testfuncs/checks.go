package instancetestfuncs

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	instanceSDK "github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	instanceV2 "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/instancehelpers"
)

var DestroyWaitTimeout = 3 * time.Minute

func CheckIPExists(tt *acctest.TestTools, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("resource not found: %s", name)
		}

		instanceAPI, zone, ID, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = instanceAPI.GetIP(&instanceSDK.GetIPRequest{
			IP:   ID,
			Zone: zone,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

// CheckBuiltSRNMatchesAPI verifies that the srn attribute of the given resource in state,
// built by the provider with BuildSRN, matches the srn returned by the API.
// This is used for instance/v1 resources, for which the SRN is only set in v2alpha1,
// and for which we build the SRN within the provider until the API migration in the
// provider is done.
func CheckBuiltSRNMatchesAPI(tt *acctest.TestTools, name string, fetchSRN func(client *scw.Client, zone scw.Zone, id string) (string, error)) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("resource not found: %s", name)
		}

		stateSRN, ok := rs.Primary.Attributes["srn"]
		if !ok || stateSRN == "" {
			return fmt.Errorf("resource %s has no srn attribute in state", name)
		}

		return checkSRNMatches(tt, name, rs.Primary.ID, stateSRN, fetchSRN)
	}
}

func checkSRNMatches(tt *acctest.TestTools, name, refID, stateSRN string, fetchSRN func(client *scw.Client, zone scw.Zone, id string) (string, error)) error {
	zone, id, err := zonal.ParseID(refID)
	if err != nil {
		return fmt.Errorf("invalid id %q for resource %s: %w", refID, name, err)
	}

	apiSRN, err := fetchSRN(tt.Meta.ScwClient(), zone, id)
	if err != nil {
		return fmt.Errorf("failed to fetch srn of %s from the API: %w", refID, err)
	}

	if apiSRN != stateSRN {
		return fmt.Errorf("srn mismatch for %s: state has %q but the API returned %q", name, stateSRN, apiSRN)
	}

	return nil
}

func fetchServerSRN(client *scw.Client, zone scw.Zone, id string) (string, error) {
	server, err := instanceV2.NewAPI(client).GetServer(&instanceV2.GetServerRequest{
		Zone:     zone,
		ServerID: id,
	})
	if err != nil {
		return "", err
	}

	return server.Srn, nil
}

func fetchSecurityGroupSRN(client *scw.Client, zone scw.Zone, id string) (string, error) {
	sg, err := instanceV2.NewAPI(client).GetSecurityGroup(&instanceV2.GetSecurityGroupRequest{
		Zone:            zone,
		SecurityGroupID: id,
	})
	if err != nil {
		return "", err
	}

	return sg.Srn, nil
}

func fetchIPSRN(client *scw.Client, zone scw.Zone, id string) (string, error) {
	region, err := zone.Region()
	if err != nil {
		return "", err
	}

	ip, err := ipam.NewAPI(client).GetIP(&ipam.GetIPRequest{
		Region: region,
		IPID:   id,
	})
	if err != nil {
		return "", err
	}

	return ip.Srn, nil
}

func CheckServerBuiltSRNMatchesAPI(tt *acctest.TestTools, name string) resource.TestCheckFunc {
	return CheckBuiltSRNMatchesAPI(tt, name, fetchServerSRN)
}

func CheckSecurityGroupBuiltSRNMatchesAPI(tt *acctest.TestTools, name string) resource.TestCheckFunc {
	return CheckBuiltSRNMatchesAPI(tt, name, fetchSecurityGroupSRN)
}

func CheckIPBuiltSRNMatchesAPI(tt *acctest.TestTools, name string) resource.TestCheckFunc {
	return CheckBuiltSRNMatchesAPI(tt, name, fetchIPSRN)
}

func CheckServersDataBuiltSRNMatchesAPI(tt *acctest.TestTools, name string, index int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("resource not found: %s", name)
		}

		idKey := fmt.Sprintf("servers.%d.id", index)
		srnKey := fmt.Sprintf("servers.%d.srn", index)

		stateSRN, ok := rs.Primary.Attributes[srnKey]
		if !ok || stateSRN == "" {
			return fmt.Errorf("resource %s has no %s attribute in state", name, srnKey)
		}

		return checkSRNMatches(tt, name, rs.Primary.Attributes[idKey], stateSRN, fetchServerSRN)
	}
}

func IsServerPresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		instanceAPI, zone, ID, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = instanceAPI.GetServer(&instanceSDK.GetServerRequest{ServerID: ID, Zone: zone})
		if err != nil {
			return err
		}

		return nil
	}
}

func IsServerDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_instance_server" {
					continue
				}

				api, zone, id, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				_, err = api.GetServer(&instanceSDK.GetServerRequest{
					ServerID: id,
					Zone:     zone,
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("server (%s) still exists", rs.Primary.ID))
				case httperrors.Is404(err):
					continue
				default:
					return retry.NonRetryableError(err)
				}
			}

			return nil
		})
	}
}

func IsServerRootVolumeDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()
		api := instancehelpers.NewBlockAndInstanceAPI(meta.ExtractScwClient(tt.Meta))

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_instance_server" {
					continue
				}

				localizedRootVolumeID, exists := rs.Primary.Attributes["root_volume.0.volume_id"]
				if !exists {
					continue
				}

				zoneStr, _, err := locality.ParseLocalizedID(rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				rootVolumeID := locality.ExpandID(localizedRootVolumeID)

				_, err = api.GetUnknownVolume(&instancehelpers.GetUnknownVolumeRequest{
					VolumeID: rootVolumeID,
					Zone:     scw.Zone(zoneStr),
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("server's root volume (%s) still exists", rootVolumeID))
				case httperrors.Is404(err):
					continue
				default:
					return retry.NonRetryableError(err)
				}
			}

			return nil
		})
	}
}

func IsIPDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_instance_ip" {
					continue
				}

				api, zone, id, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				_, err = api.GetIP(&instanceSDK.GetIPRequest{
					Zone: zone,
					IP:   id,
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("instance IP (%s) still exists", rs.Primary.ID))
				// Unexpected api error we return it
				// We check for 403 because instance API return 403 for deleted IP
				case httperrors.Is404(err) || httperrors.Is403(err):
					continue
				default:
					return retry.NonRetryableError(err)
				}
			}

			return nil
		})
	}
}

func DoesImageExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("not found: %s", n)
		}

		zone, ID, err := zonal.ParseID(rs.Primary.ID)
		if err != nil {
			return err
		}

		instanceAPI := instanceSDK.NewAPI(tt.Meta.ScwClient())

		_, err = instanceAPI.GetImage(&instanceSDK.GetImageRequest{
			ImageID: ID,
			Zone:    zone,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func IsVolumePresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]

		if !ok {
			return fmt.Errorf("not found: %s", n)
		}

		zone, id, err := zonal.ParseID(rs.Primary.ID)
		if err != nil {
			return err
		}

		instanceAPI := instanceSDK.NewAPI(tt.Meta.ScwClient())

		_, err = instanceAPI.GetVolume(&instanceSDK.GetVolumeRequest{
			VolumeID: id,
			Zone:     zone,
		})
		if err != nil {
			return fmt.Errorf("volume (%s) not found: %w", id, err)
		}

		return nil
	}
}

func IsVolumeDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()
		api := instanceSDK.NewAPI(tt.Meta.ScwClient())

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_instance_volume" {
					continue
				}

				zone, id, err := zonal.ParseID(rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				_, err = api.GetVolume(&instanceSDK.GetVolumeRequest{
					Zone:     zone,
					VolumeID: id,
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("volume (%s) still exists", rs.Primary.ID))
				case httperrors.Is404(err):
					continue
				default:
					return retry.NonRetryableError(err)
				}
			}

			return nil
		})
	}
}

func IsSnapshotPresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		instanceAPI, zone, ID, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = instanceAPI.GetSnapshot(&instanceSDK.GetSnapshotRequest{
			Zone:       zone,
			SnapshotID: ID,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func IsSnapshotDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_instance_snapshot" {
				continue
			}

			instanceAPI, zone, ID, err := instance.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
			if err != nil {
				return err
			}

			_, err = instanceAPI.GetSnapshot(&instanceSDK.GetSnapshotRequest{
				SnapshotID: ID,
				Zone:       zone,
			})

			// If no error resource still exist
			if err == nil {
				return fmt.Errorf("snapshot (%s) still exists", rs.Primary.ID)
			}

			// Unexpected api error we return it
			if !httperrors.Is404(err) {
				return err
			}
		}

		return nil
	}
}

func IsTemplateDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_instance_template" {
				continue
			}

			api := instanceV2.NewAPI(tt.Meta.ScwClient())

			zone, id, err := zonal.ParseID(rs.Primary.ID)
			if err != nil {
				return err
			}

			_, err = api.GetTemplate(&instanceV2.GetTemplateRequest{
				Zone:       zone,
				TemplateID: id,
			})
			if err != nil {
				if httperrors.Is404(err) {
					continue
				}

				return err
			}

			return fmt.Errorf("template (%s) still exists", rs.Primary.ID)
		}

		return nil
	}
}
