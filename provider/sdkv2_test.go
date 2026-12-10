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
	annotations_defaults "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/annotations/defaults"
	iamchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/iam/testfuncs"
	instancechecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/testfuncs"
	"github.com/scaleway/terraform-provider-scaleway/v2/provider"
	"github.com/stretchr/testify/assert"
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

func TestSDKProvider_DefaultAnnotationsAppliedAttribute(t *testing.T) {
	t.Parallel()

	p := provider.SDKProvider(nil)()

	// Iteration 2 rollout: SDKv2 resources that have not yet adopted the
	// default_annotations_applied attribute. As a resource adopts the
	// attribute, remove it from this list.
	exceptions := []string{
		"scaleway_account_project",
		"scaleway_account_ssh_key",
		"scaleway_apple_silicon_runner",
		"scaleway_apple_silicon_server",
		"scaleway_cockpit_alert_manager",
		"scaleway_cockpit_exporter",
		"scaleway_cockpit_source",
		"scaleway_container",
		"scaleway_container_domain",
		"scaleway_container_namespace",
		"scaleway_container_trigger",
		"scaleway_datawarehouse_database",
		"scaleway_datawarehouse_deployment",
		"scaleway_datawarehouse_user",
		"scaleway_function",
		"scaleway_function_cron",
		"scaleway_function_domain",
		"scaleway_function_namespace",
		"scaleway_function_trigger",
		"scaleway_iam_api_key",
		"scaleway_iam_application",
		"scaleway_iam_group",
		"scaleway_iam_policy",
		"scaleway_iam_ssh_key",
		"scaleway_iam_user",
		"scaleway_instance_placement_group",
		"scaleway_instance_private_nic",
		"scaleway_instance_security_group",
		"scaleway_instance_server",
		"scaleway_instance_snapshot",
		"scaleway_instance_volume",
		"scaleway_interlink_link",
		"scaleway_interlink_routing_policy",
		"scaleway_ipam_ip",
		"scaleway_k8s_cluster",
		"scaleway_k8s_pool",
		"scaleway_key_manager_key",
		"scaleway_redis_cluster",
		"scaleway_s2s_vpn_connection",
		"scaleway_s2s_vpn_customer_gateway",
		"scaleway_s2s_vpn_gateway",
		"scaleway_s2s_vpn_routing_policy",
		"scaleway_sdb_sql_database",
		"scaleway_secret",
		"scaleway_secret_version",
		"scaleway_vpc",
		"scaleway_vpc_connector",
		"scaleway_vpc_gateway_network",
		"scaleway_vpc_ingress_rule",
		"scaleway_vpc_private_network",
		"scaleway_vpc_public_gateway",
		"scaleway_vpc_public_gateway_ip",
		"scaleway_vpc_public_gateway_pat_rule",
		"scaleway_vpc_route",
	}

	var missing, extra []string

	for name, r := range p.ResourcesMap {
		sm := r.SchemaMap()
		srn, ok := sm["srn"]
		srnComputed := ok && srn.Computed
		_, hasAttr := sm[annotations_defaults.DefaultAnnotationsAppliedAttribute]

		if srnComputed && !hasAttr && !slices.Contains(exceptions, name) {
			missing = append(missing, name)
		}

		if !srnComputed && hasAttr {
			extra = append(extra, name)
		}
	}

	assert.Empty(t, missing, "resources with a computed srn are missing %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)
	assert.Empty(t, extra, "resources without a computed srn have %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)

	var dsExtra []string

	for name, ds := range p.DataSourcesMap {
		if _, ok := ds.SchemaMap()[annotations_defaults.DefaultAnnotationsAppliedAttribute]; ok {
			dsExtra = append(dsExtra, name)
		}
	}

	assert.Empty(t, dsExtra, "data sources have %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)
}
