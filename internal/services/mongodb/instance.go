package mongodb

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ipamAPI "github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	mongodb "github.com/scaleway/scaleway-sdk-go/api/mongodb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/ipam"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/instance.md
var instanceDescription string

func ResourceInstance() *schema.Resource {
	return &schema.Resource{
		Description:   instanceDescription,
		CreateContext: ResourceInstanceCreate,
		ReadContext:   ResourceInstanceRead,
		UpdateContext: ResourceInstanceUpdate,
		DeleteContext: ResourceInstanceDelete,
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultMongodbInstanceTimeout),
			Update:  schema.DefaultTimeout(defaultMongodbInstanceTimeout),
			Delete:  schema.DefaultTimeout(defaultMongodbInstanceTimeout),
			Default: schema.DefaultTimeout(defaultMongodbInstanceTimeout),
		},
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		SchemaVersion: 0,
		SchemaFunc:    instanceSchema,
		CustomizeDiff: customdiff.All(
			func(ctx context.Context, d *schema.ResourceDiff, meta any) error {
				if d.HasChange("version") {
					v := d.Get("version").(string)

					parts := strings.Split(v, ".")
					if len(parts) > 2 {
						majorMinor := parts[0] + "." + parts[1]
						if err := d.SetNew("version", majorMinor); err != nil {
							return err
						}
					}
				}

				return nil
			},
			customizeDiffPublicExposition,
		),
		Identity:         identity.DefaultRegional(),
		ResourceBehavior: schema.ResourceBehavior{MutableIdentity: true},
	}
}

func instanceSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Name of the MongoDB cluster",
		},
		"version": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "MongoDB version of the instance (e.g. '7.0'). Changing this value may trigger a blue/green upgrade that updates the Terraform state with a new instance ID",
			ConflictsWith: []string{
				"snapshot_id",
			},
		},
		"node_number": {
			Type:         schema.TypeInt,
			Required:     true,
			ValidateFunc: validation.IntAtLeast(1),
			Description:  "Number of nodes in the instance",
		},
		"node_type": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "Type of node to use for the instance",
			DiffSuppressFunc: dsf.IgnoreCase,
		},
		"user_name": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Name of the user created when the cluster is created",
			ConflictsWith: []string{
				"snapshot_id",
			},
		},
		"password": {
			Type:        schema.TypeString,
			Sensitive:   true,
			Optional:    true,
			Description: "Password of the user. Only one of `password` or `password_wo` should be specified.",
			ConflictsWith: []string{
				"snapshot_id",
				"password_wo",
			},
		},
		"password_wo": {
			Type:        schema.TypeString,
			Optional:    true,
			Sensitive:   true,
			Description: "Password of the user in [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) mode. Only one of `password` or `password_wo` should be specified. `password_wo` will not be set in the Terraform state. To update the `password_wo`, you must also update the `password_wo_version`.",
			WriteOnly:   true,
			ConflictsWith: []string{
				"snapshot_id",
				"password",
			},
			RequiredWith: []string{
				"password_wo_version",
			},
		},
		"password_wo_version": {
			Type:        schema.TypeInt,
			Optional:    true,
			Description: "The version of the [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) password. To update the `password_wo`, you must also update the `password_wo_version`.",
			RequiredWith: []string{
				"password_wo",
			},
		},
		// volume
		"volume_type": {
			Type:        schema.TypeString,
			Default:     mongodb.VolumeTypeSbs5k,
			Optional:    true,
			Description: "Volume type of the instance",
		},
		"volume_size_in_gb": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			Description:  "Volume size (in GB)",
			ValidateFunc: validation.IntDivisibleBy(5),
		},
		"snapshot_id": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "Snapshot ID to restore the MongoDB instance from",
			ConflictsWith: []string{
				"user_name",
				"password",
				"version",
			},
		},
		"private_network": {
			Type:        schema.TypeList,
			Optional:    true,
			MaxItems:    1,
			Description: "Private network to expose your mongodb instance",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"pn_id": {
						Type:             schema.TypeString,
						Required:         true,
						ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
						DiffSuppressFunc: dsf.Locality,
						Description:      "The private network ID",
					},
					// Computed
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The private network ID",
					},
					"port": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "TCP port of the endpoint",
					},
					"dns_records": {
						Type:        schema.TypeList,
						Computed:    true,
						Description: "List of DNS records for your endpoint",
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
					},

					"ips": {
						Type:        schema.TypeList,
						Computed:    true,
						Description: "List of IP addresses for your endpoint",
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
					},
				},
			},
		},
		// Computed
		"private_ip": {
			Type:        schema.TypeList,
			Computed:    true,
			Optional:    true,
			Description: "The private IPv4 address associated with the resource",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The ID of the IPv4 address resource",
					},
					"address": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The private IPv4 address",
					},
				},
			},
		},
		"public_network": {
			Type:        schema.TypeList,
			Optional:    true,
			Computed:    true,
			MaxItems:    1,
			Description: "Public network specs details",
			Deprecated:  "Use the public_exposition argument to enable the public endpoint and the public_endpoint attribute to read it",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Optional:    true,
						Computed:    true,
						Description: "ID of the public network",
					},
					"port": {
						Type:        schema.TypeInt,
						Optional:    true,
						Computed:    true,
						Description: "TCP port of the endpoint",
					},
					"dns_record": {
						Type:        schema.TypeString,
						Optional:    true,
						Computed:    true,
						Description: "The DNS record of your endpoint",
					},
				},
			},
		},
		"public_exposition": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "Whether to expose the instance publicly. Defaults to false when a private_network block is configured and true otherwise, or when a public_network block is configured.",
		},
		"public_endpoint": {
			Type:        schema.TypeMap,
			Computed:    true,
			Description: "Public endpoint of the MongoDB instance (id, dns_record and port), set when public_exposition is enabled",
			Elem:        &schema.Schema{Type: schema.TypeString},
		},
		"tags": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "List of tags [\"tag1\", \"tag2\", ...] attached to a MongoDB instance",
		},
		"snapshot_schedule_frequency_hours": {
			Type:        schema.TypeInt,
			Optional:    true,
			Computed:    true,
			Description: "Snapshot schedule frequency in hours",
		},
		"snapshot_schedule_retention_days": {
			Type:        schema.TypeInt,
			Optional:    true,
			Computed:    true,
			Description: "Snapshot schedule retention in days",
		},
		"is_snapshot_schedule_enabled": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "Enable or disable automatic snapshot scheduling",
		},
		"settings": {
			Type:        schema.TypeMap,
			Computed:    true,
			Description: "Map of engine settings applied to the instance (read-only).",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
		"created_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the creation of the MongoDB instance",
		},
		"updated_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the last update of the MongoDB instance",
		},
		// Common
		"region":     regional.Schema(),
		"project_id": account.ProjectIDSchema(),
		"tls_certificate": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "PEM-encoded TLS certificate for MongoDB",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the MongoDB instance",
		},
	}
}

func customizeDiffPublicExposition(_ context.Context, d *schema.ResourceDiff, _ any) error {
	config := d.GetRawConfig()
	if config.IsNull() || !config.IsKnown() {
		return nil
	}

	publicExposition := config.GetAttr("public_exposition")
	if !publicExposition.IsKnown() {
		return d.SetNewComputed("public_exposition")
	}

	privateNetwork := config.GetAttr("private_network")

	// Explicitly configured: let the user value flow through the plan.
	if !publicExposition.IsNull() {
		// A MongoDB instance needs at least one endpoint: reject public_exposition=false without a private_network.
		if publicExposition.False() && privateNetwork.IsKnown() && (privateNetwork.IsNull() || privateNetwork.LengthInt() == 0) {
			return errors.New("public_exposition cannot be set to false without a private_network block: the MongoDB instance will be unreachable")
		}

		return nil
	}

	// Not configured: infer the default from the endpoint blocks.
	publicNetwork := config.GetAttr("public_network")
	if !publicNetwork.IsKnown() {
		return d.SetNewComputed("public_exposition")
	}

	if !publicNetwork.IsNull() && publicNetwork.LengthInt() > 0 {
		return d.SetNew("public_exposition", true)
	}

	if !privateNetwork.IsKnown() {
		return d.SetNewComputed("public_exposition")
	}

	return d.SetNew("public_exposition", privateNetwork.IsNull() || privateNetwork.LengthInt() == 0)
}

func ResourceInstanceCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	mongodbAPI, region, err := newAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	nodeNumber := new(uint32(d.Get("node_number").(int)))

	snapshotID, exist := d.GetOk("snapshot_id")

	var res *mongodb.Instance

	if exist {
		restoreSnapshotRequest := &mongodb.RestoreSnapshotRequest{
			Region:       region,
			SnapshotID:   regional.ExpandID(snapshotID.(string)).ID,
			InstanceName: types.ExpandOrGenerateString(d.Get("name"), "mongodb"),
			NodeAmount:   *nodeNumber,
			NodeType:     d.Get("node_type").(string),
			VolumeType:   mongodb.VolumeType(d.Get("volume_type").(string)),
		}

		res, err = mongodbAPI.RestoreSnapshot(restoreSnapshotRequest, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	} else {
		version := d.Get("version").(string)
		normalizeVersion := NormalizeMongoDBVersion(version)

		var password string
		if _, ok := d.GetOk("password_wo_version"); ok {
			password = d.GetRawConfig().GetAttr("password_wo").AsString()
		} else {
			// If `password` is not set, it will be set as the default empty string
			password = d.Get("password").(string)
		}

		createReq := &mongodb.CreateInstanceRequest{
			Region:     region,
			ProjectID:  d.Get("project_id").(string),
			Name:       types.ExpandOrGenerateString(d.Get("name"), "mongodb"),
			Version:    normalizeVersion,
			NodeType:   d.Get("node_type").(string),
			NodeAmount: *nodeNumber,
			UserName:   d.Get("user_name").(string),
			Password:   password,
		}

		volumeRequestDetails := &mongodb.Volume{
			Type: mongodb.VolumeType(d.Get("volume_type").(string)),
		}
		volumeSize, volumeSizeExist := d.GetOk("volume_size_in_gb")

		if volumeSizeExist {
			volumeRequestDetails.SizeBytes = scw.Size(uint64(volumeSize.(int)) * uint64(scw.GB))
		} else {
			volumeRequestDetails.SizeBytes = scw.Size(defaultVolumeSize * uint64(scw.GB))
		}

		createReq.Volume = volumeRequestDetails

		tags, tagsExist := d.GetOk("tags")
		if tagsExist {
			createReq.Tags = types.ExpandStrings(tags)
		}

		var eps []*mongodb.EndpointSpec

		if privateNetworkList, ok := d.GetOk("private_network"); ok {
			privateNetworks := privateNetworkList.([]any)

			if len(privateNetworks) > 0 {
				pn := privateNetworks[0].(map[string]any)
				privateNetworkID := locality.ExpandID(pn["pn_id"].(string))

				if privateNetworkID != "" {
					eps = append(eps, &mongodb.EndpointSpec{
						PrivateNetwork: &mongodb.EndpointSpecPrivateNetworkDetails{
							PrivateNetworkID: privateNetworkID,
						},
					})
				}
			}
		}

		if d.Get("public_exposition").(bool) {
			eps = append(eps, &mongodb.EndpointSpec{
				PublicNetwork: &mongodb.EndpointSpecPublicNetworkDetails{},
			})
		}

		createReq.Endpoints = eps

		res, err = mongodbAPI.CreateInstance(createReq, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	if err := identity.SetRegionalIdentity(d, res.Region, res.ID); err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForInstance(ctx, mongodbAPI, res.Region, res.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	err = configureSnapshotScheduleOnCreate(ctx, d, mongodbAPI, region, res.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceInstanceRead(ctx, d, m)
}

func setInstanceState(ctx context.Context, d *schema.ResourceData, m any, mongodbAPI *mongodb.API, region scw.Region, instance *mongodb.Instance) diag.Diagnostics {
	_ = d.Set("name", instance.Name)
	_ = d.Set("version", instance.Version)
	_ = d.Set("node_number", int(instance.NodeAmount))
	_ = d.Set("node_type", instance.NodeType)
	_ = d.Set("project_id", instance.ProjectID)
	_ = d.Set("srn", instance.Srn)
	_ = d.Set("tags", instance.Tags)
	_ = d.Set("created_at", instance.CreatedAt.Format(time.RFC3339))
	_ = d.Set("region", instance.Region.String())

	if instance.SnapshotSchedule != nil {
		_ = d.Set("snapshot_schedule_frequency_hours", int(instance.SnapshotSchedule.FrequencyHours))
		_ = d.Set("snapshot_schedule_retention_days", int(instance.SnapshotSchedule.RetentionDays))
		_ = d.Set("is_snapshot_schedule_enabled", instance.SnapshotSchedule.Enabled)
	} else {
		_ = d.Set("snapshot_schedule_frequency_hours", nil)
		_ = d.Set("snapshot_schedule_retention_days", nil)
		_ = d.Set("is_snapshot_schedule_enabled", false)
	}

	if instance.Volume != nil {
		_ = d.Set("volume_type", instance.Volume.Type)
		_ = d.Set("volume_size_in_gb", int(instance.Volume.SizeBytes/scw.GB))
	}

	publicNetworkEndpoint, publicNetworkExists := flattenPublicNetwork(instance.Endpoints)
	if publicNetworkExists {
		_ = d.Set("public_network", publicNetworkEndpoint)
	}

	_ = d.Set("public_endpoint", flattenPublicEndpoint(instance.Endpoints))
	_ = d.Set("public_exposition", publicNetworkExists)

	diags := diag.Diagnostics{}
	privateIPs := []map[string]any(nil)
	authorized := true

	privateNetworkEndpoint, privateNetworkExists := flattenPrivateNetwork(instance.Endpoints)

	if privateNetworkExists {
		_ = d.Set("private_network", privateNetworkEndpoint)

		for _, endpoint := range instance.Endpoints {
			if endpoint.PrivateNetwork == nil {
				continue
			}

			opts := &ipam.GetResourcePrivateIPsOptions{
				ResourceID:       &instance.ID,
				ResourceType:     new(ipamAPI.ResourceTypeMgdbInstance),
				PrivateNetworkID: &endpoint.PrivateNetwork.PrivateNetworkID,
				ProjectID:        &instance.ProjectID,
			}

			endpointPrivateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, region, opts)

			switch {
			case err == nil:
				privateIPs = append(privateIPs, endpointPrivateIPs...)
			case httperrors.Is403(err):
				authorized = false

				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       "Unauthorized to read MongoDB Instance's private IP, please check your IAM permissions",
					Detail:        err.Error(),
					AttributePath: cty.GetAttrPath("private_ip"),
				})
			default:
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       fmt.Sprintf("Unable to get private IP for instance %q", instance.Name),
					Detail:        err.Error(),
					AttributePath: cty.GetAttrPath("private_ip"),
				})
			}

			if !authorized {
				break
			}
		}
	}

	if authorized {
		_ = d.Set("private_ip", privateIPs)
	}

	settings := make(map[string]string)
	for _, setting := range instance.Settings {
		settings[setting.Name] = setting.Value
	}

	_ = d.Set("settings", settings)

	cert, err := mongodbAPI.GetInstanceCertificate(&mongodb.GetInstanceCertificateRequest{
		Region:     region,
		InstanceID: instance.ID,
	}, scw.WithContext(ctx))

	if err == nil && cert != nil {
		certBytes, readErr := io.ReadAll(cert.Content)
		if readErr == nil {
			_ = d.Set("tls_certificate", string(certBytes))
		} else {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Failed to read MongoDB TLS certificate content",
				Detail:   readErr.Error(),
			})
		}
	}

	return diags
}

func ResourceInstanceRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	mongodbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	getReq := &mongodb.GetInstanceRequest{
		Region:     region,
		InstanceID: ID,
	}

	instance, err := mongodbAPI.GetInstance(getReq, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	diags := setInstanceState(ctx, d, m, mongodbAPI, region, instance)
	if err := identity.SetRegionalIdentity(d, instance.Region, instance.ID); err != nil {
		diags = append(diags, diag.FromErr(err)...)
	}

	return diags
}

func handleVolumeSizeUpgrade(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, id string, d *schema.ResourceData) diag.Diagnostics {
	oldSizeInterface, newSizeInterface := d.GetChange("volume_size_in_gb")
	oldSize := uint64(oldSizeInterface.(int))
	newSize := uint64(newSizeInterface.(int))

	if newSize < oldSize {
		return diag.FromErr(errors.New("volume_size_in_gb cannot be decreased"))
	}

	if newSize%5 != 0 {
		return diag.FromErr(errors.New("volume_size_in_gb must be a multiple of 5"))
	}

	upgradeInstanceRequests := mongodb.UpgradeInstanceRequest{
		InstanceID:      id,
		Region:          region,
		VolumeSizeBytes: new(scw.Size(newSize * uint64(scw.GB))),
	}

	_, err := mongodbAPI.UpgradeInstance(&upgradeInstanceRequests, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func handleVersionUpgrade(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, id string, d *schema.ResourceData) (string, diag.Diagnostics) {
	newVersion := NormalizeMongoDBVersion(d.Get("version").(string))

	upgradeInstanceRequest := mongodb.UpgradeInstanceRequest{
		InstanceID: id,
		Region:     region,
		Version:    types.ExpandStringPtr(newVersion),
	}

	upgradedInstance, err := mongodbAPI.UpgradeInstance(&upgradeInstanceRequest, scw.WithContext(ctx))
	if err != nil {
		return id, diag.FromErr(err)
	}

	if upgradedInstance.ID != id {
		tflog.Info(ctx, fmt.Sprintf("Version upgrade created new instance, updating ID from %s to %s", id, upgradedInstance.ID))
		oldInstanceID := id

		id = upgradedInstance.ID
		if err := identity.SetRegionalIdentity(d, region, id); err != nil {
			return id, diag.FromErr(err)
		}

		_, err = waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate))
		if err != nil && !httperrors.Is404(err) {
			return id, diag.FromErr(err)
		}

		if err := deleteOldInstanceAfterUpgrade(ctx, mongodbAPI, region, oldInstanceID, d.Timeout(schema.TimeoutUpdate)); err != nil {
			tflog.Warn(ctx, fmt.Sprintf("Failed to clean up old instance %s: %v", oldInstanceID, err))

			return id, diag.Diagnostics{
				{
					Severity: diag.Warning,
					Summary:  "Failed to clean up old MongoDB instance after version upgrade",
					Detail: fmt.Sprintf(
						"Failed to delete old instance %s after blue/green version upgrade: %v. Please delete it manually to avoid unexpected costs.",
						oldInstanceID, err,
					),
				},
			}
		}
	} else {
		_, err = waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return id, diag.FromErr(err)
		}
	}

	return id, nil
}

// deleteOldInstanceAfterUpgrade deletes the old instance after a blue/green upgrade.
// The old instance may be in a transient state (e.g. error) right after the upgrade,
// so this function retries the deletion until it succeeds or the timeout is reached.
func deleteOldInstanceAfterUpgrade(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, oldInstanceID string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	if timeout == 0 {
		deadline = time.Now().Add(defaultMongodbInstanceTimeout)
	}

	retryInterval := defaultWaitMongodbInstanceRetryInterval
	if transport.DefaultWaitRetryInterval != nil {
		retryInterval = *transport.DefaultWaitRetryInterval
	}

	deleteRequested := false

	for time.Now().Before(deadline) && !deleteRequested {
		instance, err := mongodbAPI.GetInstance(&mongodb.GetInstanceRequest{
			Region:     region,
			InstanceID: oldInstanceID,
		}, scw.WithContext(ctx))
		if err != nil {
			if httperrors.Is404(err) {
				tflog.Info(ctx, fmt.Sprintf("Old instance %s already deleted", oldInstanceID))

				return nil
			}

			tflog.Warn(ctx, fmt.Sprintf("Failed to get old instance %s status: %v", oldInstanceID, err))
		} else {
			switch instance.Status {
			case mongodb.InstanceStatusDeleting:
				tflog.Info(ctx, fmt.Sprintf("Old instance %s is already deleting, waiting...", oldInstanceID))

				deleteRequested = true
			case mongodb.InstanceStatusReady, mongodb.InstanceStatusError, mongodb.InstanceStatusLocked:
				_, err = mongodbAPI.DeleteInstance(&mongodb.DeleteInstanceRequest{
					Region:     region,
					InstanceID: oldInstanceID,
				}, scw.WithContext(ctx))
				if err != nil {
					if httperrors.Is404(err) {
						return nil
					}

					tflog.Warn(ctx, fmt.Sprintf("Failed to delete old instance %s (status=%s): %v", oldInstanceID, instance.Status, err))
				} else {
					tflog.Info(ctx, fmt.Sprintf("Old instance %s deletion requested", oldInstanceID))

					deleteRequested = true
				}
			default:
				tflog.Info(ctx, fmt.Sprintf("Old instance %s is in status %s, waiting before deletion attempt", oldInstanceID, instance.Status))
			}
		}

		if !deleteRequested {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryInterval):
			}
		}
	}

	if !deleteRequested {
		_, err := mongodbAPI.DeleteInstance(&mongodb.DeleteInstanceRequest{
			Region:     region,
			InstanceID: oldInstanceID,
		}, scw.WithContext(ctx))
		if err != nil && !httperrors.Is404(err) {
			return fmt.Errorf("failed to delete old instance %s after timeout: %w", oldInstanceID, err)
		}
	}

	_, err := waitForInstance(ctx, mongodbAPI, region, oldInstanceID, timeout)
	if err != nil && !httperrors.Is404(err) {
		return fmt.Errorf("error waiting for old instance %s deletion: %w", oldInstanceID, err)
	}

	return nil
}

func handleInstanceUpdate(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, id string, d *schema.ResourceData) diag.Diagnostics {
	shouldUpdateInstance := false
	req := &mongodb.UpdateInstanceRequest{
		Region:     region,
		InstanceID: id,
	}

	if d.HasChange("name") {
		req.Name = types.ExpandStringPtr(d.Get("name"))
		shouldUpdateInstance = true
	}

	if d.HasChange("tags") {
		if tags := types.ExpandUpdatedStringsPtr(d.Get("tags")); tags != nil {
			req.Tags = tags
			shouldUpdateInstance = true
		}
	}

	if updateSnapshotScheduleFields(d, req) {
		shouldUpdateInstance = true
	}

	if shouldUpdateInstance {
		_, err := mongodbAPI.UpdateInstance(req, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

func ResourceInstanceUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	mongodbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	////////////////////
	// Upgrade instance
	////////////////////
	if d.HasChange("volume_size_in_gb") {
		if diag := handleVolumeSizeUpgrade(ctx, mongodbAPI, region, ID, d); diag != nil {
			return diag
		}
	}

	var diags diag.Diagnostics

	if d.HasChange("version") {
		var upgradeDiags diag.Diagnostics

		ID, upgradeDiags = handleVersionUpgrade(ctx, mongodbAPI, region, ID, d)

		diags = append(diags, upgradeDiags...)
		if upgradeDiags.HasError() {
			return diags
		}
	}

	////////////////////
	// Update instance
	////////////////////
	if diag := handleInstanceUpdate(ctx, mongodbAPI, region, ID, d); diag != nil {
		return diag
	}

	////////////////////
	// Update user
	////////////////////

	shouldUpdateUser := false
	updateUserRequest := mongodb.UpdateUserRequest{
		Name:       d.Get("user_name").(string),
		Region:     region,
		InstanceID: ID,
	}

	if d.HasChange("user_name") {
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Warning,
			Summary:  "Change in 'user_name' detected",
			Detail: "[WARN] The 'user_name' field was changed, but this functionality is not supported yet. " +
				"As a result, no changes were applied to the instance. " +
				"Please be aware that changing the 'user_name' will not modify the instance at this time.",
		})
	}

	if password, ok := d.GetOk("password"); ok {
		if d.HasChange("password") {
			// Check password field is being set (not just removed)
			updateUserRequest.Password = types.ExpandStringPtr(password.(string))
			shouldUpdateUser = true
		}
	} else if _, ok := d.GetOk("password_wo_version"); ok {
		if d.HasChange("password_wo_version") {
			updateUserRequest.Password = types.ExpandStringPtr(d.GetRawConfig().GetAttr("password_wo").AsString())
			shouldUpdateUser = true
		}
	}

	if shouldUpdateUser {
		_, err = mongodbAPI.UpdateUser(&updateUserRequest, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	////////////////////
	// Endpoints
	////////////////////
	if diags := updatePrivateNetworkEndpoints(ctx, mongodbAPI, region, ID, d); diags.HasError() {
		return diags
	}

	if diags := updatePublicEndpoint(ctx, mongodbAPI, region, ID, d); diags.HasError() {
		return diags
	}

	_, err = waitForInstance(ctx, mongodbAPI, region, ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	return append(diags, ResourceInstanceRead(ctx, d, m)...)
}

// updatePrivateNetworkEndpoints reconciles the private network endpoint on update: it deletes the
// existing one and recreates it from the configured private_network block.
func updatePrivateNetworkEndpoints(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, id string, d *schema.ResourceData) diag.Diagnostics {
	if !d.HasChange("private_network") {
		return nil
	}

	res, err := waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	for _, e := range res.Endpoints {
		if e.PrivateNetwork == nil {
			continue
		}

		if err := mongodbAPI.DeleteEndpoint(&mongodb.DeleteEndpointRequest{EndpointID: e.ID, Region: region}, scw.WithContext(ctx)); err != nil {
			return diag.FromErr(err)
		}
	}

	if _, err := waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate)); err != nil {
		return diag.FromErr(err)
	}

	privateNetworkList, ok := d.GetOk("private_network")
	if !ok {
		return nil
	}

	privateNetworks := privateNetworkList.([]any)
	if len(privateNetworks) == 0 {
		return nil
	}

	pn := privateNetworks[0].(map[string]any)

	privateNetworkID := locality.ExpandID(pn["pn_id"].(string))
	if privateNetworkID == "" {
		return nil
	}

	_, err = mongodbAPI.CreateEndpoint(&mongodb.CreateEndpointRequest{
		InstanceID: id,
		Endpoint:   &mongodb.EndpointSpec{PrivateNetwork: &mongodb.EndpointSpecPrivateNetworkDetails{PrivateNetworkID: privateNetworkID}},
		Region:     region,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

// updatePublicEndpoint toggles the public endpoint on update based on public_exposition.
func updatePublicEndpoint(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, id string, d *schema.ResourceData) diag.Diagnostics {
	if !d.HasChanges("public_exposition", "public_network") {
		return nil
	}

	res, err := waitForInstance(ctx, mongodbAPI, region, id, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	_, publicExists := flattenPublicNetwork(res.Endpoints)
	wantPublic := d.Get("public_exposition").(bool)

	switch {
	case !wantPublic && publicExists:
		if err := deletePublicEndpoints(ctx, mongodbAPI, region, res.Endpoints); err != nil {
			return diag.FromErr(err)
		}
	case wantPublic && !publicExists:
		_, err := mongodbAPI.CreateEndpoint(&mongodb.CreateEndpointRequest{
			InstanceID: id,
			Endpoint:   &mongodb.EndpointSpec{PublicNetwork: &mongodb.EndpointSpecPublicNetworkDetails{}},
			Region:     region,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

// deletePublicEndpoints removes every public (load balancer) endpoint of a MongoDB instance.
func deletePublicEndpoints(ctx context.Context, mongodbAPI *mongodb.API, region scw.Region, endpoints []*mongodb.Endpoint) error {
	for _, e := range endpoints {
		if e.PublicNetwork == nil {
			continue
		}

		err := mongodbAPI.DeleteEndpoint(&mongodb.DeleteEndpointRequest{
			EndpointID: e.ID,
			Region:     region,
		}, scw.WithContext(ctx))
		if err != nil {
			return err
		}
	}

	return nil
}

func ResourceInstanceDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	mongodbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForInstance(ctx, mongodbAPI, region, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = mongodbAPI.DeleteInstance(&mongodb.DeleteInstanceRequest{
		Region:     region,
		InstanceID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForInstance(ctx, mongodbAPI, region, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	d.SetId("")

	return nil
}

func updateSnapshotScheduleFields(d *schema.ResourceData, req *mongodb.UpdateInstanceRequest) bool {
	hasUpdates := false

	if d.HasChange("snapshot_schedule_frequency_hours") {
		req.SnapshotScheduleFrequencyHours = types.ExpandUint32Ptr(d.Get("snapshot_schedule_frequency_hours"))
		hasUpdates = true
	}

	if d.HasChange("snapshot_schedule_retention_days") {
		req.SnapshotScheduleRetentionDays = types.ExpandUint32Ptr(d.Get("snapshot_schedule_retention_days"))
		hasUpdates = true
	}

	if d.HasChange("is_snapshot_schedule_enabled") {
		req.IsSnapshotScheduleEnabled = types.ExpandBoolPtr(d.Get("is_snapshot_schedule_enabled"))
		hasUpdates = true
	}

	return hasUpdates
}

func configureSnapshotScheduleOnCreate(ctx context.Context, d *schema.ResourceData, mongodbAPI *mongodb.API, region scw.Region, instanceID string) error {
	mustUpdate := false
	updateReq := &mongodb.UpdateInstanceRequest{
		Region:     region,
		InstanceID: instanceID,
	}

	if snapshotFrequency, ok := d.GetOk("snapshot_schedule_frequency_hours"); ok {
		updateReq.SnapshotScheduleFrequencyHours = new(uint32(snapshotFrequency.(int)))
		mustUpdate = true
	}

	if snapshotRetention, ok := d.GetOk("snapshot_schedule_retention_days"); ok {
		updateReq.SnapshotScheduleRetentionDays = new(uint32(snapshotRetention.(int)))
		mustUpdate = true
	}

	if snapshotEnabled, ok := d.GetOk("is_snapshot_schedule_enabled"); ok {
		updateReq.IsSnapshotScheduleEnabled = new(snapshotEnabled.(bool))
		mustUpdate = true
	}

	if mustUpdate {
		_, err := mongodbAPI.UpdateInstance(updateReq, scw.WithContext(ctx))
		if err != nil {
			return err
		}

		_, err = waitForInstance(ctx, mongodbAPI, region, instanceID, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return err
		}
	}

	return nil
}
