package rdb_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	rdbSDK "github.com/scaleway/scaleway-sdk-go/api/rdb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/rdb"
	rdbchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/rdb/testfuncs"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccDatabase_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	latestEngineVersion := rdbchecks.GetLatestEngineVersion(tt, postgreSQLEngineName)

	instanceName := "TestAccScalewayRdbDatabase_Basic"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             rdbchecks.IsInstanceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource scaleway_rdb_instance main {
						name = "%s"
						node_type = "db-dev-s"
						engine = %q
						is_ha_cluster = false
						tags = [ "terraform-test", "scaleway_rdb_user", "minimal" ]
					}

					resource scaleway_rdb_database main {
						instance_id = scaleway_rdb_instance.main.id
						name = "foo"
					}`, instanceName, latestEngineVersion),
				Check: resource.ComposeTestCheckFunc(
					isDatabasePresent(tt, "scaleway_rdb_instance.main", "scaleway_rdb_database.main"),
					resource.TestCheckResourceAttr("scaleway_rdb_database.main", "name", "foo"),
				),
			},
			{
				ResourceName:      "scaleway_rdb_database.main",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccDatabase_ManualDelete(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	latestEngineVersion := rdbchecks.GetLatestEngineVersion(tt, postgreSQLEngineName)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             rdbchecks.IsInstanceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_rdb_instance" "pgsql" {
						name           = "bug"
						node_type      = "db-dev-m"
						engine         = %q
						is_ha_cluster  = false
						disable_backup = true
						user_name      = "admin"
						password       = "thiZ_is_v&ry_s3cret"
						tags           = ["bug"]
					}

					resource "scaleway_rdb_user" "bug" {
						instance_id = scaleway_rdb_instance.pgsql.id
						name        = "bug"
						password    = "thiZ_is_v&ry_s3cret"
						is_admin    = false
					}

					resource "scaleway_rdb_database" "bug" {
						instance_id = scaleway_rdb_instance.pgsql.id
						name        = "bug"
					}

					resource "scaleway_rdb_privilege" "bug" {
						instance_id   = scaleway_rdb_instance.pgsql.id
						user_name     = "bug"
						database_name = "bug"
						permission    = "all"

						depends_on = [scaleway_rdb_user.bug, scaleway_rdb_database.bug]
					}
				`, latestEngineVersion),
				Check: resource.ComposeTestCheckFunc(
					isDatabasePresent(tt, "scaleway_rdb_instance.pgsql", "scaleway_rdb_database.bug"),
					resource.TestCheckResourceAttr("scaleway_rdb_database.bug", "name", "bug"),
				),
			},
		},
	})
}

// TestAccDatabase_DeletedOutOfBand reproduces issue #4680: when the database is deleted
// outside Terraform, the read must treat it as a 404 (removed from state) instead of
// failing with "database <name> not found". After the out-of-band delete, the plan simply
// wants to recreate the database rather than erroring on refresh.
func TestAccDatabase_DeletedOutOfBand(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	latestEngineVersion := rdbchecks.GetLatestEngineVersion(tt, postgreSQLEngineName)

	config := fmt.Sprintf(`
		resource "scaleway_rdb_instance" "main" {
			name          = "TestAccScalewayRdbDatabase_DeletedOutOfBand"
			node_type     = "db-dev-s"
			engine        = %q
			is_ha_cluster = false
			tags          = ["terraform-test", "scaleway_rdb_database", "out-of-band"]
		}

		resource "scaleway_rdb_database" "main" {
			instance_id = scaleway_rdb_instance.main.id
			name        = "foo"
		}`, latestEngineVersion)

	var databaseID string

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             rdbchecks.IsInstanceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					isDatabasePresent(tt, "scaleway_rdb_instance.main", "scaleway_rdb_database.main"),
					func(state *terraform.State) error {
						rs, ok := state.RootModule().Resources["scaleway_rdb_database.main"]
						if !ok {
							return errors.New("resource scaleway_rdb_database.main not found in state")
						}

						databaseID = rs.Primary.ID

						return nil
					},
				),
			},
			{
				PreConfig: func() {
					region, instanceID, databaseName, err := rdb.ResourceRdbDatabaseParseID(databaseID)
					if err != nil {
						t.Fatalf("parsing database id %q: %s", databaseID, err)
					}

					api, _, _, err := rdb.NewAPIWithRegionAndID(tt.Meta, region.String()+"/"+instanceID)
					if err != nil {
						t.Fatalf("building rdb api: %s", err)
					}

					err = api.DeleteDatabase(&rdbSDK.DeleteDatabaseRequest{
						Region:     region,
						InstanceID: instanceID,
						Name:       databaseName,
					})
					if err != nil {
						t.Fatalf("deleting database out of band: %s", err)
					}

					// DeleteDatabase is effectively synchronous, but poll until the database is
					// actually gone so the following refresh is reliable even if the API defers
					// the delete under load.
					err = retry.RetryContext(tt.T.Context(), 5*time.Minute, func() *retry.RetryError {
						res, errList := api.ListDatabases(&rdbSDK.ListDatabasesRequest{
							Region:     region,
							InstanceID: instanceID,
							Name:       &databaseName,
						})
						if errList != nil {
							return retry.NonRetryableError(errList)
						}

						if len(res.Databases) > 0 {
							return retry.RetryableError(errors.New("database still present after delete"))
						}

						return nil
					})
					if err != nil {
						t.Fatalf("waiting for database deletion: %s", err)
					}
				},
				// Refresh only (no apply): the read must drop the deleted database from
				// state without erroring, so the plan then wants to recreate it.
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func isDatabasePresent(tt *acctest.TestTools, instance string, database string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		instanceResource, ok := state.RootModule().Resources[instance]
		if !ok {
			return fmt.Errorf("resource not found: %s", instance)
		}

		databaseResource, ok := state.RootModule().Resources[database]
		if !ok {
			return fmt.Errorf("resource database not found: %s", database)
		}

		rdbAPI, _, _, err := rdb.NewAPIWithRegionAndID(tt.Meta, instanceResource.Primary.ID)
		if err != nil {
			return err
		}

		region, instanceID, databaseName, err := rdb.ResourceRdbDatabaseParseID(databaseResource.Primary.ID)
		if err != nil {
			return err
		}

		var databases *rdbSDK.ListDatabasesResponse

		err = transport.RetryOnStatus(tt.T.Context(), transport.IAMPropagation, func(ctx context.Context) error {
			var err error

			databases, err = rdbAPI.ListDatabases(&rdbSDK.ListDatabasesRequest{
				Region:     region,
				InstanceID: instanceID,
				Name:       &databaseName,
				Managed:    nil,
				Owner:      nil,
				OrderBy:    "",
			})

			return err
		})
		if err != nil {
			return err
		}

		if len(databases.Databases) != 1 {
			return errors.New("no database found")
		}

		return nil
	}
}

func TestDatabaseParseIDWithWronglyFormatedIdReturnError(t *testing.T) {
	region, _, _, err := rdb.ResourceRdbDatabaseParseID("notandid")
	require.Error(t, err)
	assert.Empty(t, region)
	assert.Equal(t, "can't parse user resource id: notandid", err.Error())
}

func TestDatabaseParseID(t *testing.T) {
	region, instanceID, dbname, err := rdb.ResourceRdbDatabaseParseID("region/instanceid/dbname")
	require.NoError(t, err)
	assert.Equal(t, scw.Region("region"), region)
	assert.Equal(t, "instanceid", instanceID)
	assert.Equal(t, "dbname", dbname)
}

// TestDatabaseImportByID verifies that importing a database by its ID
// passes the ID through unchanged, so the subsequent Read can populate
// instance_id and other attributes.
func TestDatabaseImportByID(t *testing.T) {
	r := rdb.ResourceDatabase()
	require.NotNil(t, r.Importer)
	require.NotNil(t, r.Importer.StateContext)

	resourceID := "fr-par/11111111-1111-1111-1111-111111111111/mydb"

	data := r.Data(&sdkterraform.InstanceState{
		ID: resourceID,
	})

	results, err := r.Importer.StateContext(t.Context(), data, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, resourceID, results[0].Id())

	// Verify the ID can be parsed by ResourceRdbDatabaseParseID
	region, instanceID, dbName, err := rdb.ResourceRdbDatabaseParseID(results[0].Id())
	require.NoError(t, err)
	assert.Equal(t, scw.Region("fr-par"), region)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", instanceID)
	assert.Equal(t, "mydb", dbName)
}

// TestDatabaseImportByIdentity verifies that importing a database via its
// resource identity (region + instance_id + database_name) correctly
// constructs d.Id() from the identity attributes. This is the fix for the
// issue where ImportStatePassthroughContext left instance_id null after
// identity-based import, causing a fatal in-place update on the next apply.
//
// See: https://github.com/scaleway/terraform-provider-scaleway/issues
func TestDatabaseImportByIdentity(t *testing.T) {
	r := rdb.ResourceDatabase()
	require.NotNil(t, r.Importer)
	require.NotNil(t, r.Importer.StateContext)

	instanceUUID := "11111111-1111-1111-1111-111111111111"
	dbName := "mydb"

	// Simulate identity-based import: d.Id() is empty, identity has region + instance_id + database_name
	data := r.Data(&sdkterraform.InstanceState{
		Identity: map[string]string{
			"region":        "fr-par",
			"instance_id":   instanceUUID,
			"database_name": dbName,
		},
	})

	results, err := r.Importer.StateContext(t.Context(), data, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)

	// The importer should construct d.Id() as "fr-par/<instance-uuid>/<db-name>"
	expectedID := "fr-par/" + instanceUUID + "/" + dbName
	assert.Equal(t, expectedID, results[0].Id())

	// Verify the constructed ID can be parsed by ResourceRdbDatabaseParseID
	region, instanceID, parsedDBName, err := rdb.ResourceRdbDatabaseParseID(results[0].Id())
	require.NoError(t, err)
	assert.Equal(t, scw.Region("fr-par"), region)
	assert.Equal(t, instanceUUID, instanceID)
	assert.Equal(t, dbName, parsedDBName)
}
