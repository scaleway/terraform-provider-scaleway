package provider_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	iamchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/iam/testfuncs"
	instancechecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/testfuncs"
	"github.com/scaleway/terraform-provider-scaleway/v2/provider"
	"github.com/stretchr/testify/require"
)

func TestSDKProvider_SchemaFuncIsUsed(t *testing.T) {
	p := provider.SDKProvider(nil)()
	for name, d := range p.ResourcesMap {
		if d.SchemaFunc == nil {
			t.Errorf("SchemaFunc for resource %s is nil", name)
		}

		if d.Schema != nil {
			t.Errorf("Schema for resource %s is %v, want nil", name, d.Schema)
		}
	}
}

func TestAccProvider_InstanceIPZones(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	ctx := t.Context()

	resource.ParallelTest(t, resource.TestCase{
		ProviderFactories: func() map[string]func() (*schema.Provider, error) {
			metaProd, err := meta.NewMeta(ctx, &meta.Config{
				TerraformVersion: "terraform-tests",
				ForceZone:        scw.ZoneFrPar2,
				HTTPClient:       tt.Meta.HTTPClient(),
			})
			require.NoError(t, err)

			metaDev, err := meta.NewMeta(ctx, &meta.Config{
				TerraformVersion: "terraform-tests",
				ForceZone:        scw.ZoneFrPar1,
				HTTPClient:       tt.Meta.HTTPClient(),
			})
			require.NoError(t, err)

			return map[string]func() (*schema.Provider, error){
				"prod": func() (*schema.Provider, error) {
					return provider.SDKProvider(&provider.Config{Meta: metaProd})(), nil
				},
				"dev": func() (*schema.Provider, error) {
					return provider.SDKProvider(&provider.Config{Meta: metaDev})(), nil
				},
			}
		}(),
		CheckDestroy: iamchecks.CheckSSHKeyDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource scaleway_instance_ip dev {
					  provider = "dev"
					}

					resource scaleway_instance_ip prod {
					  provider = "prod"
					}
`,
				Check: resource.ComposeTestCheckFunc(
					instancechecks.CheckIPExists(tt, "scaleway_instance_ip.prod"),
					instancechecks.CheckIPExists(tt, "scaleway_instance_ip.dev"),
					resource.TestCheckResourceAttr("scaleway_instance_ip.prod", "zone", "fr-par-2"),
					resource.TestCheckResourceAttr("scaleway_instance_ip.dev", "zone", "fr-par-1"),
				),
			},
		},
	})
}

func TestAccProvider_SSHKeys(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	SSHKeyName := "TestAccScalewayProvider_SSHKeys"
	SSHKey := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEEYrzDOZmhItdKaDAEqJQ4ORS2GyBMtBozYsK5kiXXX opensource@scaleway.com"

	ctx := t.Context()

	resource.ParallelTest(t, resource.TestCase{
		ProviderFactories: func() map[string]func() (*schema.Provider, error) {
			metaProd, err := meta.NewMeta(ctx, &meta.Config{
				TerraformVersion: "terraform-tests",
				HTTPClient:       tt.Meta.HTTPClient(),
			})
			require.NoError(t, err)

			metaDev, err := meta.NewMeta(ctx, &meta.Config{
				TerraformVersion: "terraform-tests",
				HTTPClient:       tt.Meta.HTTPClient(),
			})
			require.NoError(t, err)

			return map[string]func() (*schema.Provider, error){
				"prod": func() (*schema.Provider, error) {
					return provider.SDKProvider(&provider.Config{Meta: metaProd})(), nil
				},
				"dev": func() (*schema.Provider, error) {
					return provider.SDKProvider(&provider.Config{Meta: metaDev})(), nil
				},
			}
		}(),
		CheckDestroy: iamchecks.CheckSSHKeyDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_account_ssh_key" "prod" {
						provider   = "prod"
						name 	   = "%[1]s"
						public_key = "%[2]s"
					}

					resource "scaleway_account_ssh_key" "dev" {
						provider   = "dev"
						name 	   = "%[1]s"
						public_key = "%[2]s"
					}
				`, SSHKeyName, SSHKey),
				Check: resource.ComposeTestCheckFunc(
					iamchecks.CheckSSHKeyExists(tt, "scaleway_account_ssh_key.prod"),
					iamchecks.CheckSSHKeyExists(tt, "scaleway_account_ssh_key.dev"),
				),
			},
		},
	})
}

func TestSDKProvider_ResourceIdentityNotEmpty(t *testing.T) {
	exceptions := []string{
		"scaleway_account_ssh_key",
		"scaleway_baremetal_server",
		"scaleway_block_snapshot",
		"scaleway_block_volume",
		"scaleway_container",
		"scaleway_container_cron",
		"scaleway_container_domain",
		"scaleway_container_namespace",
		"scaleway_container_token",
		"scaleway_container_trigger",
		"scaleway_datawarehouse_deployment",
		"scaleway_datawarehouse_user",
		"scaleway_datawarehouse_database",
		"scaleway_domain_record",
		"scaleway_domain_zone",
		"scaleway_function",
		"scaleway_function_cron",
		"scaleway_function_domain",
		"scaleway_function_namespace",
		"scaleway_function_token",
		"scaleway_function_trigger",
		"scaleway_iam_group_membership",
		"scaleway_iam_policy",
		"scaleway_inference_deployment",
		"scaleway_inference_model",
		"scaleway_instance_server",
		"scaleway_iot_device",
		"scaleway_iot_hub",
		"scaleway_iot_network",
		"scaleway_iot_route",
		"scaleway_ipam_ip",
		"scaleway_ipam_ip_reverse_dns",
		"scaleway_job_definition",
		"scaleway_key_manager_key",
		"scaleway_mnq_nats_account",
		"scaleway_mnq_nats_credentials",
		"scaleway_mnq_sns",
		"scaleway_mnq_sns_credentials",
		"scaleway_mnq_sns_topic",
		"scaleway_mnq_sns_topic_subscription",
		"scaleway_object",
		"scaleway_object_bucket",
		"scaleway_object_bucket_acl",
		"scaleway_object_bucket_lock_configuration",
		"scaleway_object_bucket_policy",
		"scaleway_object_bucket_website_configuration",
		"scaleway_redis_cluster",
		"scaleway_rdb_acl",
		"scaleway_rdb_database",
		"scaleway_rdb_database_backup",
		"scaleway_rdb_instance",
		"scaleway_rdb_privilege",
		"scaleway_rdb_read_replica",
		"scaleway_rdb_user",
		"scaleway_rdb_snapshot",
		"scaleway_registry_namespace",
		"scaleway_sdb_sql_database",
		"scaleway_vpc_public_gateway_dhcp",
		"scaleway_vpc_public_gateway_dhcp_reservation",
	}

	p := provider.SDKProvider(nil)()
	for name, d := range p.ResourcesMap {
		if d.Identity == nil && !slices.Contains(exceptions, name) {
			t.Errorf("Identity for resource %s is nil", name)
		}
	}
}

func TestSDKProvider_ResourceImporterNotEmpty(t *testing.T) {
	p := provider.SDKProvider(nil)()
	for name, d := range p.ResourcesMap {
		if d.Importer == nil {
			t.Errorf("Importer for resource %s is nil", name)
		}
	}
}

func TestSDKProvider_DataSourceExistForEachResource(t *testing.T) {
	exceptions := []string{
		"scaleway_apple_silicon_runner",
		"scaleway_apple_silicon_server",
		"scaleway_cockpit_alert_manager",
		"scaleway_cockpit_token",
		"scaleway_container_cron",
		"scaleway_container_domain",
		"scaleway_container_token",
		"scaleway_container_trigger",
		"scaleway_datawarehouse_database",
		"scaleway_datawarehouse_deployment",
		"scaleway_datawarehouse_user",
		"scaleway_domain_registration",
		"scaleway_edge_services_head_stage",
		"scaleway_edge_services_plan",
		"scaleway_file_filesystem",
		"scaleway_flexible_ip_mac_address",
		"scaleway_function_cron",
		"scaleway_function_domain",
		"scaleway_function_token",
		"scaleway_function_trigger",
		"scaleway_iam_group_membership",
		"scaleway_inference_deployment",
		"scaleway_instance_ip_reverse_dns",
		"scaleway_instance_security_group_rules",
		"scaleway_instance_user_data",
		"scaleway_iot_network",
		"scaleway_iot_route",
		"scaleway_ipam_ip_reverse_dns",
		"scaleway_job_definition",
		"scaleway_k8s_acl",
		"scaleway_lb_acl",
		"scaleway_lb_private_network",
		"scaleway_mnq_nats_account",
		"scaleway_mnq_nats_credentials",
		"scaleway_mnq_sns_credentials",
		"scaleway_mnq_sns_topic",
		"scaleway_mnq_sns_topic_subscription",
		"scaleway_mnq_sqs_credentials",
		"scaleway_mnq_sqs_queue",
		"scaleway_mongodb_snapshot",
		"scaleway_mongodb_user",
		"scaleway_object_bucket_acl",
		"scaleway_object_bucket_lock_configuration",
		"scaleway_object_bucket_website_configuration",
		"scaleway_opensearch_user",
		"scaleway_rdb_read_replica",
		"scaleway_rdb_snapshot",
		"scaleway_rdb_user",
		"scaleway_sdb_sql_database",
		"scaleway_tem_blocked_list",
		"scaleway_tem_domain_validation",
		"scaleway_tem_webhook",
		"scaleway_vpc_public_gateway_ip_reverse_dns",
	}

	p := provider.SDKProvider(nil)()
	for name := range p.ResourcesMap {
		if p.DataSourcesMap[name] == nil && !slices.Contains(exceptions, name) {
			t.Errorf("DataSource does not exist for %s", name)
		}
	}
}

func TestSDKProvider_DataSourceDescriptionNotEmpty(t *testing.T) {
	p := provider.SDKProvider(nil)()
	for name, d := range p.DataSourcesMap {
		if d.Description == "" {
			t.Errorf("Description for data source %s is empty", name)
		}
	}
}

func TestSDKProvider_ResourceDescriptionNotEmpty(t *testing.T) {
	p := provider.SDKProvider(nil)()
	for name, r := range p.ResourcesMap {
		if r.Description == "" {
			t.Errorf("Description for resource %s is empty", name)
		}
	}
}

// hasSRNAttribute reports whether the schema has an "srn" attribute, either
// at the top level or nested inside a resource block.
func hasSRNAttribute(s map[string]*schema.Schema) bool {
	for name, a := range s {
		if name == "srn" {
			return true
		}

		if nested, ok := a.Elem.(*schema.Resource); ok {
			if hasSRNAttribute(nested.Schema) {
				return true
			}
		}
	}

	return false
}

func TestSDKProvider_ResourceHasSRNAttribute(t *testing.T) {
	// Resources for which the namespace already implements srn, but
	// srns are specifically not present for these resources in their API:
	noSrnOnResources := []string{
		"scaleway_cockpit_token",
		"scaleway_domain_record",
		"scaleway_function_token",
		"scaleway_instance_user_data",
		"scaleway_lb_private_network",
		"scaleway_mongodb_user",
		"scaleway_vpc_acl",
	}

	// APIs are not yet populating any srns:
	waitingForAPI := []string{
		"scaleway_domain_registration", // #4767
		"scaleway_domain_zone",         // #4767
		"scaleway_edge_services_backend_stage",
		"scaleway_edge_services_cache_stage",
		"scaleway_edge_services_dns_stage",
		"scaleway_edge_services_head_stage",
		"scaleway_edge_services_pipeline",
		"scaleway_edge_services_plan",
		"scaleway_edge_services_route_stage",
		"scaleway_edge_services_tls_stage",
		"scaleway_edge_services_waf_stage",
		"scaleway_iot_device",                 // #4772
		"scaleway_iot_hub",                    // #4772
		"scaleway_iot_network",                // #4772
		"scaleway_iot_route",                  // #4772
		"scaleway_mnq_nats_account",           // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_nats_credentials",       // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sns",                    // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sns_credentials",        // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sns_topic",              // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sns_topic_subscription", // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sqs",                    // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sqs_credentials",        // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sqs_queue",              // no srns in v1beta1, srns will be implemented in v2
		"scaleway_object",
		"scaleway_object_bucket",
		"scaleway_object_bucket_acl",
		"scaleway_object_bucket_lock_configuration",
		"scaleway_object_bucket_server_side_encryption_configuration",
		"scaleway_object_bucket_website_configuration",
		"scaleway_rdb_acl",
		"scaleway_rdb_database",
		"scaleway_rdb_database_backup",
		"scaleway_rdb_instance",
		"scaleway_rdb_privilege",
		"scaleway_rdb_read_replica",
		"scaleway_rdb_snapshot",
		"scaleway_rdb_user",
		"scaleway_registry_namespace", // #4769
		"scaleway_tem_blocked_list",
		"scaleway_tem_domain",
		"scaleway_tem_domain_validation",
		"scaleway_tem_webhook",
	}

	deprecated := []string{
		"scaleway_container_token",
		"scaleway_instance_image", // image notion removed in instance api v2alpha1
		"scaleway_vpc_public_gateway_dhcp",
		"scaleway_vpc_public_gateway_dhcp_reservation",
	}

	customProviderResources := []string{
		"scaleway_iam_group_membership", // could integrate group SRN, but not necessarily relevant.
	}

	exceptions := slices.Concat(noSrnOnResources, waitingForAPI, deprecated, customProviderResources)

	p := provider.SDKProvider(nil)()
	for name, r := range p.ResourcesMap {
		if slices.Contains(exceptions, name) {
			continue
		}

		if !hasSRNAttribute(r.SchemaMap()) {
			t.Errorf("Resource %s does not have an srn attribute", name)
		}
	}
}

func TestSDKProvider_DataSourceHasSRNAttribute(t *testing.T) {
	// Resources for which the namespace already implements srn, but
	// srns are specifically not present for these resources in their API:
	noSrnOnResources := []string{
		"scaleway_apple_silicon_os",
		"scaleway_audit_trail_event",
		"scaleway_baremetal_partition_schema",
		"scaleway_cockpit_config",
		"scaleway_cockpit_preconfigured_alert",
		"scaleway_cockpit_products",
		"scaleway_domain_record",
		"scaleway_instance_server_type",
		"scaleway_key_manager_verify",
		"scaleway_marketplace_image",
		"scaleway_mongodb_databases",
		"scaleway_redis_cluster_versions",
		"scaleway_redis_node_types",
		"scaleway_vpc_acl",
	}

	// APIs are not yet populating any srns:
	waitingForAPI := []string{
		"scaleway_billing_consumptions",
		"scaleway_billing_invoices",
		"scaleway_domain_registration", // #4767
		"scaleway_domain_zone",         // #4767
		"scaleway_edge_services_backend_stage",
		"scaleway_edge_services_cache_stage",
		"scaleway_edge_services_dns_stage",
		"scaleway_edge_services_pipeline",
		"scaleway_edge_services_route_stage",
		"scaleway_edge_services_tls_stage",
		"scaleway_edge_services_waf_stage",
		"scaleway_iot_device", // #4772
		"scaleway_iot_hub",    // #4772
		"scaleway_mnq_sns",    // no srns in v1beta1, srns will be implemented in v2
		"scaleway_mnq_sqs",    // no srns in v1beta1, srns will be implemented in v2
		"scaleway_object",
		"scaleway_object_bucket",
		"scaleway_object_bucket_server_side_encryption_configuration",
		"scaleway_rdb_acl",
		"scaleway_rdb_database",
		"scaleway_rdb_database_backup",
		"scaleway_rdb_database_engines",
		"scaleway_rdb_instance",
		"scaleway_rdb_node_types",
		"scaleway_rdb_privilege",
		"scaleway_registry_image",     // #4769
		"scaleway_registry_image_tag", // #4769
		"scaleway_registry_namespace", // #4769
		"scaleway_tem_domain",
		"scaleway_tem_offer_subscription",
	}

	deprecated := []string{
		"scaleway_instance_image", // (image notion removed in instance api v2alpha1)
		"scaleway_vpc_public_gateway_dhcp",
		"scaleway_vpc_public_gateway_dhcp_reservation",
	}

	customProviderResources := []string{
		"scaleway_availability_zones",
		"scaleway_config",
	}

	exceptions := slices.Concat(noSrnOnResources, waitingForAPI, deprecated, customProviderResources)

	p := provider.SDKProvider(nil)()
	for name, d := range p.DataSourcesMap {
		if slices.Contains(exceptions, name) {
			continue
		}

		if !hasSRNAttribute(d.SchemaMap()) {
			t.Errorf("DataSource %s does not have an srn attribute", name)
		}
	}
}
