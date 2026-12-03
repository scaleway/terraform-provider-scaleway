package rdb

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	ipamAPI "github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	"github.com/scaleway/scaleway-sdk-go/api/rdb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/cdf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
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
		CreateContext: ResourceRdbInstanceCreate,
		ReadContext:   ResourceRdbInstanceRead,
		UpdateContext: ResourceRdbInstanceUpdate,
		DeleteContext: ResourceRdbInstanceDelete,
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultInstanceTimeout),
			Read:    schema.DefaultTimeout(defaultInstanceTimeout),
			Update:  schema.DefaultTimeout(defaultInstanceUpdateTimeout),
			Delete:  schema.DefaultTimeout(defaultInstanceTimeout),
			Default: schema.DefaultTimeout(defaultInstanceTimeout),
		},
		Importer:      identity.DefaultRegionalImporter(),
		SchemaVersion: 0,
		SchemaFunc:    instanceSchema,
		CustomizeDiff: customdiff.All(
			cdf.LocalityCheck("clone_from", "private_network.#.pn_id"),
			customizeDiffCloneFromInherited,
			customizeDiffPublicExposition),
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
			Description: "Name of the database instance",
		},
		"node_type": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "The type of database instance you want to create",
			DiffSuppressFunc: dsf.IgnoreCase,
		},
		"engine": {
			Type:             schema.TypeString,
			Optional:         true,
			Computed:         true,
			Description:      "Database's engine version name (e.g., 'PostgreSQL-16', 'MySQL-8'). Changing this value triggers a blue/green upgrade using MajorUpgradeWorkflow with automatic endpoint migration",
			DiffSuppressFunc: dsf.IgnoreCase,
			ConflictsWith: []string{
				"snapshot_id",
				"clone_from",
			},
		},
		"snapshot_id": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "ID of an existing snapshot to create a new instance from. This allows restoring a database instance to the state captured in the specified snapshot. Conflicts with the `engine` and `clone_from` attributes.",
			ConflictsWith: []string{
				"engine",
				"clone_from",
			},
		},
		"clone_from": {
			Type:             schema.TypeString,
			Optional:         true,
			ForceNew:         true,
			Description:      "ID of an existing Database Instance to clone. The clone includes all databases, users, and permissions. Conflicts with the `engine` and `snapshot_id` attributes.",
			ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
			DiffSuppressFunc: dsf.Locality,
			ConflictsWith: []string{
				"engine",
				"snapshot_id",
			},
		},
		"is_ha_cluster": {
			Type:             schema.TypeBool,
			Optional:         true,
			Computed:         true,
			Description:      "Enable or disable high availability for the database instance",
			DiffSuppressFunc: diffSuppressCloneInheritedBool("is_ha_cluster"),
		},
		"disable_backup": {
			Type:             schema.TypeBool,
			Optional:         true,
			Computed:         true,
			Description:      "Disable automated backup for the database instance",
			DiffSuppressFunc: diffSuppressCloneInheritedBool("disable_backup"),
		},
		"backup_schedule_frequency": {
			Type:        schema.TypeInt,
			Optional:    true,
			Computed:    true,
			Description: "Backup schedule frequency in hours",
		},
		"backup_schedule_retention": {
			Type:        schema.TypeInt,
			Optional:    true,
			Computed:    true,
			Description: "Backup schedule retention in days",
		},
		"backup_same_region": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "Boolean to store logical backups in the same region as the database instance",
		},
		"user_name": {
			Type:        schema.TypeString,
			ForceNew:    true,
			Optional:    true,
			Computed:    true,
			Description: "Identifier for the first user of the database instance",
		},
		"password": {
			Type:          schema.TypeString,
			Sensitive:     true,
			Optional:      true,
			Description:   "Password for the first user of the database instance. Only one of `password` or `password_wo` should be specified.",
			ConflictsWith: []string{"password_wo"},
		},
		"password_wo": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Password for the first user of the database instance in [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) mode. Only one of `password` or `password_wo` should be specified. `password_wo` will not be set in the Terraform state. To update the `password_wo`, you must also update the `password_wo_version`.",
			WriteOnly:     true,
			ConflictsWith: []string{"password"},
			RequiredWith:  []string{"password_wo_version"},
		},
		"password_wo_version": {
			Type:         schema.TypeInt,
			Optional:     true,
			Description:  "The version of the [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) password. To update the `password_wo`, you must also update the `password_wo_version`.",
			RequiredWith: []string{"password_wo"},
		},
		"settings": {
			Type: schema.TypeMap,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Map of engine settings to be set on a running instance.",
			Computed:    true,
			Optional:    true,
		},
		"init_settings": {
			Type: schema.TypeMap,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Map of engine settings to be set at database initialisation.",
			ForceNew:    true,
			Optional:    true,
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "List of tags [\"tag1\", \"tag2\", ...] attached to a database instance",
		},
		"volume_type": {
			Type:             schema.TypeString,
			Default:          rdb.VolumeTypeLssd,
			Optional:         true,
			ValidateDiagFunc: verify.ValidateEnum[rdb.VolumeType](),
			Description:      "Type of volume where data are stored",
		},
		"volume_size_in_gb": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			Description:  "Volume size (in GB) when volume_type is not lssd",
			ValidateFunc: validation.IntDivisibleBy(5),
		},
		"private_network": {
			Type:        schema.TypeList,
			Optional:    true,
			MaxItems:    1,
			Description: "List of private network to expose your database instance",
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
					"endpoint_id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The endpoint ID",
					},
					"ip_net": {
						Type:             schema.TypeString,
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: validateRdbPrivateNetworkIPNet,
						Description:      "The IP with the given mask within the private subnet",
					},
					"ip": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The IP of your Instance within the private service",
					},
					"port": {
						Type:         schema.TypeInt,
						Optional:     true,
						Computed:     true,
						ValidateFunc: validation.IsPortNumber,
						Description:  "The port of your private service",
					},
					"name": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The name of your private service",
					},
					"hostname": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The hostname of your endpoint",
					},
					"enable_ipam": {
						Type:        schema.TypeBool,
						Optional:    true,
						Computed:    true,
						Description: "Whether or not the private network endpoint should be configured with IPAM",
					},
					"zone": zonal.Schema(),
				},
			},
		},
		"read_replicas": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "Read replicas of the database instance",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"ip": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "IP of the replica",
					},
					"port": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "Port of the replica",
					},
					"name": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Name of the replica",
					},
				},
			},
		},
		"certificate": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Certificate of the database instance",
		},
		"load_balancer": {
			Type:             schema.TypeList,
			Optional:         true,
			Computed:         true,
			MaxItems:         1,
			Description:      "Load balancer of the database instance",
			DiffSuppressFunc: LoadBalancerDiffSuppressFunc,
			Deprecated:       "Use the public_exposition argument to enable the public endpoint and the public_endpoint attribute to read it",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					// Computed
					"endpoint_id": {
						Type:        schema.TypeString,
						Optional:    true,
						Computed:    true,
						Description: "The endpoint ID",
					},
					"ip": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The IP of your load balancer service",
					},
					"port": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "The port of your load balancer service",
					},
					"name": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The name of your load balancer service",
					},
					"hostname": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The hostname of your endpoint",
					},
				},
			},
		},
		"logs_policy": {
			Type:        schema.TypeList,
			Optional:    true,
			Computed:    true,
			Description: "Logs policy configuration for remote logs retention on the Database Instance",
			MaxItems:    1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"max_age_retention": {
						Type:        schema.TypeInt,
						Optional:    true,
						Computed:    true,
						Description: "The max age (in days) of remote logs to keep on the Database Instance",
					},
					"total_disk_retention": {
						Type:        schema.TypeInt,
						Optional:    true,
						Computed:    true,
						Description: "The max disk size (in bytes) of remote logs to keep on the Database Instance",
					},
				},
			},
		},
		"encryption_at_rest": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Enable or disable encryption at rest for the database instance",
		},
		"upgradable_versions": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "List of available engine versions for upgrade",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Version ID for upgrade requests",
					},
					"name": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Engine name",
					},
					"version": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Version string",
					},
					"minor_version": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Minor version string",
					},
				},
			},
		},
		"maintenances": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "List of scheduled maintenance events on the database instance",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"starts_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Start date of the maintenance window",
					},
					"stops_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "End date of the maintenance window",
					},
					"closed_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Closed maintenance date",
					},
					"reason": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Maintenance information message",
					},
					"status": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Status of the maintenance",
					},
					"forced_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "Time when Scaleway-side maintenance will be applied",
					},
					"is_applicable": {
						Type:        schema.TypeBool,
						Computed:    true,
						Description: "Whether the maintenance can be applied by the user",
					},
				},
			},
		},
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
		"public_exposition": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "Whether to expose the instance publicly. Defaults to false when a private_network block is configured and true otherwise, or when a load_balancer block is configured.",
		},
		"public_endpoint": {
			Type:        schema.TypeMap,
			Computed:    true,
			Description: "Public endpoint of the database instance (hostname, ip and port), set when public_exposition is enabled",
			Elem:        &schema.Schema{Type: schema.TypeString},
		},
		// Common
		"region":          regional.Schema(),
		"organization_id": account.OrganizationIDSchema(),
		"project_id":      account.ProjectIDSchema(),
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

	if !publicExposition.IsNull() {
		if publicExposition.False() && privateNetwork.IsKnown() && (privateNetwork.IsNull() || privateNetwork.LengthInt() == 0) {
			return errors.New("public_exposition cannot be set to false without a private_network block: the database instance will be unreachable")
		}

		return nil
	}

	// Not configured: infer the default from the endpoint blocks.
	loadBalancer := config.GetAttr("load_balancer")
	if !loadBalancer.IsKnown() {
		return d.SetNewComputed("public_exposition")
	}

	if !loadBalancer.IsNull() && loadBalancer.LengthInt() > 0 {
		return d.SetNew("public_exposition", true)
	}

	if !privateNetwork.IsKnown() {
		return d.SetNewComputed("public_exposition")
	}

	return d.SetNew("public_exposition", privateNetwork.IsNull() || privateNetwork.LengthInt() == 0)
}

//gocyclo:ignore
func ResourceRdbInstanceCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	rdbAPI, region, err := newAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var id string

	if cloneFrom, ok := d.GetOk("clone_from"); ok {
		cloneReq := &rdb.CloneInstanceRequest{
			Region:     region,
			InstanceID: locality.ExpandID(cloneFrom),
			Name:       types.ExpandOrGenerateString(d.Get("name"), "rdb"),
			NodeType:   types.ExpandStringPtr(d.Get("node_type")),
		}

		res, err := rdbAPI.CloneInstance(cloneReq, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		// Set ID early so a later endpoint failure does not leave a billed instance out of state.
		if err := identity.SetRegionalIdentity(d, region, res.ID); err != nil {
			return diag.FromErr(err)
		}

		id = res.ID

		instance, err := waitForRDBInstance(ctx, rdbAPI, region, res.ID, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}

		// CloneInstance inherits HA from the source. Apply an explicit is_ha_cluster only.
		if wantHA := types.GetBool(d, "is_ha_cluster"); wantHA != nil && wantHA.(bool) != instance.IsHaCluster {
			_, err = rdbAPI.UpgradeInstance(&rdb.UpgradeInstanceRequest{
				Region:     region,
				InstanceID: res.ID,
				EnableHa:   types.ExpandBoolPtr(wantHA), //nolint:staticcheck // deprecated but still valid, will update in https://github.com/scaleway/terraform-provider-scaleway/issues/4272
			}, scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}

			instance, err = waitForRDBInstance(ctx, rdbAPI, region, res.ID, d.Timeout(schema.TimeoutCreate))
			if err != nil {
				return diag.FromErr(err)
			}
		}

		cloneUpdate := &rdb.UpdateInstanceRequest{
			Region:     region,
			InstanceID: res.ID,
		}
		cloneMustUpdate := false

		if rawTag, tagExist := d.GetOk("tags"); tagExist {
			cloneUpdate.Tags = new(types.ExpandStrings(rawTag))
			cloneMustUpdate = true
		}

		// CloneInstance inherits the backup schedule. Apply an explicit disable_backup only.
		if wantDisable := types.GetBool(d, "disable_backup"); wantDisable != nil {
			disabled := wantDisable.(bool)
			if instance.BackupSchedule == nil || instance.BackupSchedule.Disabled != disabled {
				cloneUpdate.IsBackupScheduleDisabled = &disabled
				cloneMustUpdate = true
			}
		}

		if cloneMustUpdate {
			_, err = rdbAPI.UpdateInstance(cloneUpdate, scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}
		}

		if diags := configureEndpointsAfterInheritedLB(ctx, rdbAPI, region, res.ID, d); diags.HasError() {
			return diags
		}
	} else if regionalSnapshotID, ok := d.GetOk("snapshot_id"); ok {
		_, snapshotID, err := regional.ParseID(regionalSnapshotID.(string))
		if err != nil {
			return diag.FromErr(err)
		}

		createReqFromSnapshot := &rdb.CreateInstanceFromSnapshotRequest{
			SnapshotID:   snapshotID,
			Region:       region,
			InstanceName: types.ExpandOrGenerateString(d.Get("name"), "rdb"),
			IsHaCluster:  new(d.Get("is_ha_cluster").(bool)), //nolint:staticcheck // deprecated but still valid, will update in https://github.com/scaleway/terraform-provider-scaleway/issues/4272
			NodeType:     new(d.Get("node_type").(string)),
		}

		res, err := rdbAPI.CreateInstanceFromSnapshot(createReqFromSnapshot, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		// Set ID early so a later endpoint failure does not leave a billed instance out of state.
		if err := identity.SetRegionalIdentity(d, region, res.ID); err != nil {
			return diag.FromErr(err)
		}

		id = res.ID

		_, err = waitForRDBInstance(ctx, rdbAPI, region, res.ID, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}

		if err := applyInstanceTagsFromConfig(ctx, rdbAPI, region, res.ID, d); err != nil {
			return diag.FromErr(err)
		}

		if diags := configureEndpointsAfterInheritedLB(ctx, rdbAPI, region, res.ID, d); diags.HasError() {
			return diags
		}
	} else {
		var password string
		if _, ok := d.GetOk("password_wo_version"); ok {
			password = d.GetRawConfig().GetAttr("password_wo").AsString()
		} else {
			// If `password` is not set, it will be set as the default empty string
			password = d.Get("password").(string)
		}

		createReq := &rdb.CreateInstanceRequest{
			Region:        region,
			ProjectID:     types.ExpandStringPtr(d.Get("project_id")),
			Name:          types.ExpandOrGenerateString(d.Get("name"), "rdb"),
			NodeType:      d.Get("node_type").(string),
			Engine:        d.Get("engine").(string),
			IsHaCluster:   d.Get("is_ha_cluster").(bool), //nolint:staticcheck // deprecated but still valid, will update in https://github.com/scaleway/terraform-provider-scaleway/issues/4272
			DisableBackup: d.Get("disable_backup").(bool),
			UserName:      d.Get("user_name").(string),
			Password:      password,
			VolumeType:    rdb.VolumeType(d.Get("volume_type").(string)),
			Encryption: &rdb.EncryptionAtRest{
				Enabled: d.Get("encryption_at_rest").(bool),
			},
		}

		if initSettings, ok := d.GetOk("init_settings"); ok {
			createReq.InitSettings = expandInstanceSettings(initSettings)
		}

		rawTag, tagExist := d.GetOk("tags")
		if tagExist {
			createReq.Tags = types.ExpandStrings(rawTag)
		}

		// Init Endpoints
		endpoints, diags := collectEndpointSpecs(d)
		if diags.HasError() {
			return diags
		}

		for _, warning := range diags {
			tflog.Warn(ctx, warning.Detail)
		}

		createReq.InitEndpoints = endpoints

		if size, ok := d.GetOk("volume_size_in_gb"); ok {
			if createReq.VolumeType == rdb.VolumeTypeLssd {
				return diag.FromErr(fmt.Errorf("volume_size_in_gb should not be used with volume_type %s", rdb.VolumeTypeLssd.String()))
			}

			createReq.VolumeSize = scw.Size(uint64(size.(int)) * uint64(scw.GB))
		}

		res, err := rdbAPI.CreateInstance(createReq, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		if err := identity.SetRegionalIdentity(d, region, res.ID); err != nil {
			return diag.FromErr(err)
		}

		id = res.ID

		if len(endpoints) == 0 && !d.Get("public_exposition").(bool) {
			if diags := deleteLoadBalancerEndpoints(ctx, rdbAPI, region, id, d.Timeout(schema.TimeoutCreate)); diags.HasError() {
				return diags
			}

			if _, err := waitForRDBInstance(ctx, rdbAPI, region, id, d.Timeout(schema.TimeoutCreate)); err != nil {
				return diag.FromErr(err)
			}
		}
	}

	mustUpdate := false
	updateReq := &rdb.UpdateInstanceRequest{
		Region:     region,
		InstanceID: id,
	}
	// Configure Schedule Backup
	// BackupScheduleFrequency and BackupScheduleRetention can only configure after instance creation.
	// For clones, an omitted disable_backup inherits the source schedule (handled above / via diff suppress).
	_, isClone := d.GetOk("clone_from")
	if isClone {
		if wantDisable := types.GetBool(d, "disable_backup"); wantDisable != nil && !wantDisable.(bool) {
			updateReq.BackupSameRegion = types.ExpandBoolPtr(d.Get("backup_same_region"))
			updateReq.IsBackupScheduleDisabled = new(false)

			if backupScheduleFrequency, okFrequency := d.GetOk("backup_schedule_frequency"); okFrequency {
				updateReq.BackupScheduleFrequency = new(uint32(backupScheduleFrequency.(int)))
			}

			if backupScheduleRetention, okRetention := d.GetOk("backup_schedule_retention"); okRetention {
				updateReq.BackupScheduleRetention = new(uint32(backupScheduleRetention.(int)))
			}

			mustUpdate = true
		}
	} else if !d.Get("disable_backup").(bool) {
		updateReq.BackupSameRegion = types.ExpandBoolPtr(d.Get("backup_same_region"))
		updateReq.IsBackupScheduleDisabled = new(d.Get("disable_backup").(bool))

		if backupScheduleFrequency, okFrequency := d.GetOk("backup_schedule_frequency"); okFrequency {
			updateReq.BackupScheduleFrequency = new(uint32(backupScheduleFrequency.(int)))
		}

		if backupScheduleRetention, okRetention := d.GetOk("backup_schedule_retention"); okRetention {
			updateReq.BackupScheduleRetention = new(uint32(backupScheduleRetention.(int)))
		}

		mustUpdate = true
	}

	policyRaw, exist := d.GetOk("logs_policy")
	if exist {
		updateReq.LogsPolicy = expandInstanceLogsPolicy(policyRaw)
		mustUpdate = true
	}

	if mustUpdate {
		_, err = waitForRDBInstance(ctx, rdbAPI, region, id, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}

		_, err = rdbAPI.UpdateInstance(updateReq, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}
	// Configure Instance settings
	if settings, ok := d.GetOk("settings"); ok {
		res, err := waitForRDBInstance(ctx, rdbAPI, region, id, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}

		_, err = rdbAPI.SetInstanceSettings(&rdb.SetInstanceSettingsRequest{
			InstanceID: res.ID,
			Region:     region,
			Settings:   expandInstanceSettings(settings),
		})
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceRdbInstanceRead(ctx, d, m)
}

func applyInstanceTagsFromConfig(ctx context.Context, rdbAPI *rdb.API, region scw.Region, instanceID string, d *schema.ResourceData) error {
	rawTag, tagExist := d.GetOk("tags")
	if !tagExist {
		return nil
	}

	_, err := rdbAPI.UpdateInstance(&rdb.UpdateInstanceRequest{
		Region:     region,
		InstanceID: instanceID,
		Tags:       new(types.ExpandStrings(rawTag)),
	}, scw.WithContext(ctx))

	return err
}

// configureEndpointsAfterInheritedLB configures PN/LB after APIs that always provision a default
// load-balancer endpoint and have no InitEndpoints (CloneInstance, CreateInstanceFromSnapshot).
// Keep the inherited LB when public exposition is enabled; otherwise create PN then remove the LB
// (order preserved for existing snapshot cassettes).
func configureEndpointsAfterInheritedLB(ctx context.Context, rdbAPI *rdb.API, region scw.Region, instanceID string, d *schema.ResourceData) diag.Diagnostics {
	_, wantPrivateNetwork := d.GetOk("private_network")
	if d.Get("public_exposition").(bool) {
		if !wantPrivateNetwork {
			return nil
		}

		if _, err := waitForRDBInstance(ctx, rdbAPI, region, instanceID, d.Timeout(schema.TimeoutCreate)); err != nil {
			return diag.FromErr(err)
		}

		if diags := createPrivateNetworkEndpoints(ctx, rdbAPI, region, instanceID, d); diags.HasError() {
			return diags
		}

		if _, err := waitForRDBInstance(ctx, rdbAPI, region, instanceID, d.Timeout(schema.TimeoutCreate)); err != nil {
			return diag.FromErr(err)
		}

		return nil
	}

	if diags := createPrivateNetworkEndpoints(ctx, rdbAPI, region, instanceID, d); diags.HasError() {
		return diags
	}

	if diags := deleteLoadBalancerEndpoints(ctx, rdbAPI, region, instanceID, d.Timeout(schema.TimeoutCreate)); diags.HasError() {
		return diags
	}

	if wantPrivateNetwork {
		if _, err := waitForRDBInstance(ctx, rdbAPI, region, instanceID, d.Timeout(schema.TimeoutCreate)); err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

// createPrivateNetworkEndpoints creates private network endpoints for an instance
func createPrivateNetworkEndpoints(ctx context.Context, rdbAPI *rdb.API, region scw.Region, instanceID string, d *schema.ResourceData) diag.Diagnostics {
	if pn, pnExist := d.GetOk("private_network"); pnExist {
		ipamConfig, staticConfig := getIPConfigCreate(d, "ip_net")

		privateEndpoints, diags := expandPrivateNetwork(pn, pnExist, ipamConfig, staticConfig)
		if diags.HasError() {
			return diags
		}

		for _, warning := range diags {
			tflog.Warn(ctx, warning.Detail)
		}

		for _, e := range privateEndpoints {
			_, err := rdbAPI.CreateEndpoint(
				&rdb.CreateEndpointRequest{Region: region, InstanceID: instanceID, EndpointSpec: e},
				scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	return nil
}

func deleteLoadBalancerEndpoints(ctx context.Context, rdbAPI *rdb.API, region scw.Region, instanceID string, timeout time.Duration) diag.Diagnostics {
	res, err := waitForRDBInstance(ctx, rdbAPI, region, instanceID, timeout)
	if err != nil {
		return diag.FromErr(err)
	}

	for _, endpoint := range res.Endpoints {
		if endpoint.LoadBalancer == nil {
			continue
		}

		err := rdbAPI.DeleteEndpoint(&rdb.DeleteEndpointRequest{
			EndpointID: endpoint.ID,
			Region:     region,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

// validateRdbPrivateNetworkIPNet validates that ip_net is a valid CIDR and warns that setting it
// provisions the endpoint in `static` mode, which is not registered in the VPC IPAM and DNS.
func validateRdbPrivateNetworkIPNet(v any, path cty.Path) diag.Diagnostics {
	diags := validation.ToDiagFunc(validation.IsCIDR)(v, path)
	if diags.HasError() {
		return diags
	}

	return append(diags, diag.Diagnostic{
		Severity:      diag.Warning,
		Summary:       "Private Network endpoint will use `static` provisioning mode",
		Detail:        "Setting `ip_net` creates a static service IP that is not registered in the VPC IPAM and DNS. The endpoint may be unreachable from other resources in the same VPC (no dataplane routing, no `.internal` DNS record). Reserved IPs (`scaleway_ipam_ip`) are not supported for Managed Databases. Use `enable_ipam = true` instead for an IPAM-managed endpoint with working VPC routing and DNS.",
		AttributePath: path,
	})
}

// collectEndpointSpecs collects all endpoint specifications for instance creation
func collectEndpointSpecs(d *schema.ResourceData) ([]*rdb.EndpointSpec, diag.Diagnostics) {
	var endpoints []*rdb.EndpointSpec

	var diags diag.Diagnostics

	// Add private network endpoints
	if pn, pnExist := d.GetOk("private_network"); pnExist {
		ipamConfig, staticConfig := getIPConfigCreate(d, "ip_net")

		privateEndpoints, pnDiags := expandPrivateNetwork(pn, pnExist, ipamConfig, staticConfig)
		if pnDiags.HasError() {
			return nil, pnDiags
		}

		diags = append(diags, pnDiags...)

		endpoints = append(endpoints, privateEndpoints...)
	}

	// Add load balancer endpoint. Without any private network endpoint, the API
	// provisions a load balancer by default, so only send it explicitly alongside one.
	if d.Get("public_exposition").(bool) && len(endpoints) > 0 {
		endpoints = append(endpoints, expandLoadBalancer())
	}

	return endpoints, diags
}

func setInstanceState(ctx context.Context, d *schema.ResourceData, m any, rdbAPI *rdb.API, region scw.Region, res *rdb.Instance) diag.Diagnostics {
	_ = d.Set("name", res.Name)
	_ = d.Set("node_type", res.NodeType)
	_ = d.Set("engine", res.Engine)
	_ = d.Set("is_ha_cluster", res.IsHaCluster)
	_ = d.Set("disable_backup", res.BackupSchedule.Disabled)
	_ = d.Set("backup_schedule_frequency", int(res.BackupSchedule.Frequency))
	_ = d.Set("backup_schedule_retention", int(res.BackupSchedule.Retention))
	_ = d.Set("backup_same_region", res.BackupSameRegion)
	_ = d.Set("tags", types.FlattenSliceString(res.Tags))

	if res.Volume != nil {
		_ = d.Set("volume_type", res.Volume.Type)
		_ = d.Set("volume_size_in_gb", int(res.Volume.Size/scw.GB))
	}

	_ = d.Set("read_replicas", []string{})
	_ = d.Set("region", string(region))
	_ = d.Set("organization_id", res.OrganizationID)
	_ = d.Set("project_id", res.ProjectID)

	if res.Encryption != nil {
		_ = d.Set("encryption_at_rest", res.Encryption.Enabled)
	}

	upgradableVersions := make([]map[string]any, len(res.UpgradableVersion))
	for i, version := range res.UpgradableVersion {
		upgradableVersions[i] = map[string]any{
			"id":            version.ID,
			"name":          version.Name,
			"version":       version.Version,
			"minor_version": version.MinorVersion,
		}
	}

	_ = d.Set("upgradable_versions", upgradableVersions)
	_ = d.Set("maintenances", FlattenInstanceMaintenances(res.Maintenances))

	// set user and password
	if user, ok := d.GetOk("user_name"); ok {
		_ = d.Set("user_name", user.(string))
	} else {
		users, err := rdbAPI.ListUsers(&rdb.ListUsersRequest{
			Region:     region,
			InstanceID: res.ID,
		}, scw.WithContext(ctx), scw.WithAllPages())
		if err != nil {
			return diag.FromErr(err)
		}

		for _, u := range users.Users {
			if u.IsAdmin {
				_ = d.Set("user_name", u.Name)

				break
			}
		}
	}

	if v, ok := d.GetOk("password"); ok {
		_ = d.Set("password", v.(string))
	}

	// set certificate
	cert, err := rdbAPI.GetInstanceCertificate(&rdb.GetInstanceCertificateRequest{
		Region:     region,
		InstanceID: res.ID,
	})
	if err != nil {
		return diag.FromErr(err)
	}

	certContent, err := io.ReadAll(cert.Content)
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("certificate", string(certContent))

	// set settings
	_ = d.Set("settings", flattenInstanceSettings(res.Settings))
	_ = d.Set("init_settings", flattenInstanceSettings(res.InitSettings))

	// set logs policy
	_ = d.Set("logs_policy", flattenInstanceLogsPolicy(res.LogsPolicy))

	// set endpoints
	diags := diag.Diagnostics{}
	privateIPs := []map[string]any(nil)
	authorized := true

	pnI, pnExist := flattenPrivateNetwork(res.Endpoints)
	_ = d.Set("private_network", pnI)

	if pnExist {
		// Read private IP if possible
		for _, endpoint := range res.Endpoints {
			if endpoint.PrivateNetwork == nil || endpoint.PrivateNetwork.ProvisioningMode != rdb.EndpointPrivateNetworkDetailsProvisioningModeIpam {
				continue
			}

			opts := &ipam.GetResourcePrivateIPsOptions{
				ResourceID:       &res.ID,
				ResourceType:     new(ipamAPI.ResourceTypeRdbInstance),
				PrivateNetworkID: &endpoint.PrivateNetwork.PrivateNetworkID,
				ProjectID:        &res.ProjectID,
			}

			endpointPrivateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, region, opts)

			switch {
			case err == nil:
				privateIPs = append(privateIPs, endpointPrivateIPs...)
			case httperrors.Is403(err):
				authorized = false

				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       "Unauthorized to read RDB Instance's private IP, please check your IAM permissions",
					Detail:        err.Error(),
					AttributePath: cty.GetAttrPath("private_ip"),
				})
			default:
				diags = append(diags, diag.Diagnostic{
					Severity:      diag.Warning,
					Summary:       fmt.Sprintf("Unable to get private IP for instance %q", res.Name),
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

	lbI, lbExists := flattenLoadBalancer(res.Endpoints)
	_ = d.Set("load_balancer", lbI)
	_ = d.Set("public_endpoint", flattenPublicEndpoint(res.Endpoints))
	_ = d.Set("public_exposition", lbExists)

	return diags
}

// readInstanceIntoState fetches the instance and sets state without calling identity.SetRegionalIdentity.
// Use this for data sources which do not have Identity schema.
func readInstanceIntoState(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	rdbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	// verify resource is ready
	res, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutRead))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	return setInstanceState(ctx, d, m, rdbAPI, region, res)
}

func ResourceRdbInstanceRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	diags := readInstanceIntoState(ctx, d, m)
	if diags.HasError() {
		return diags
	}

	if d.Id() == "" {
		return diags
	}

	_, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	if err := identity.SetRegionalIdentity(d, region, ID); err != nil {
		return diag.FromErr(err)
	}

	return diags
}

//gocyclo:ignore
func ResourceRdbInstanceUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	rdbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	////////////////////
	// Upgrade instance
	////////////////////
	upgradeInstanceRequests := []rdb.UpgradeInstanceRequest(nil)

	rdbInstance, err := rdbAPI.GetInstance(&rdb.GetInstanceRequest{
		Region:     region,
		InstanceID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	diskIsFull := rdbInstance.Status == rdb.InstanceStatusDiskFull
	volType := rdb.VolumeType(d.Get("volume_type").(string))

	// Volume type and size
	if d.HasChanges("volume_type", "volume_size_in_gb") {
		switch volType {
		case rdb.VolumeTypeSbs5k, rdb.VolumeTypeSbs15k:
			if d.HasChange("volume_type") {
				upgradeInstanceRequests = append(upgradeInstanceRequests,
					rdb.UpgradeInstanceRequest{
						Region:     region,
						InstanceID: ID,
						VolumeType: &volType,
					})
			}

			if d.HasChange("volume_size_in_gb") {
				oldSizeInterface, newSizeInterface := d.GetChange("volume_size_in_gb")
				oldSize := uint64(oldSizeInterface.(int))
				newSize := uint64(newSizeInterface.(int))

				if newSize < oldSize {
					return diag.FromErr(errors.New("volume_size_in_gb cannot be decreased"))
				}

				if newSize%5 != 0 {
					return diag.FromErr(errors.New("volume_size_in_gb must be a multiple of 5"))
				}

				upgradeInstanceRequests = append(upgradeInstanceRequests,
					rdb.UpgradeInstanceRequest{
						Region:     region,
						InstanceID: ID,
						VolumeSize: new(newSize * uint64(scw.GB)),
					})
			}
		case rdb.VolumeTypeLssd:
			_, ok := d.GetOk("volume_size_in_gb")
			if d.HasChange("volume_size_in_gb") && ok {
				return diag.FromErr(fmt.Errorf("volume_size_in_gb should be used with volume_type %s or %s only", rdb.VolumeTypeSbs5k.String(), rdb.VolumeTypeSbs15k.String()))
			}

			if d.HasChange("volume_type") {
				upgradeInstanceRequests = append(upgradeInstanceRequests,
					rdb.UpgradeInstanceRequest{
						Region:     region,
						InstanceID: ID,
						VolumeType: &volType,
					})
			}
		default:
			return diag.FromErr(fmt.Errorf("unknown volume_type %s", volType.String()))
		}
	}

	// Node type
	if d.HasChange("node_type") {
		// Upgrading the node_type with block storage is not allowed when the disk is full, so if we are in this case,
		// we can only allow this action if an increase of the size of the volume is also scheduled before it.
		// With local storage (lssd), the volume size is tied to the node_type, so bumping the node_type is the only
		// way to increase storage and must therefore be allowed even when the disk is full.
		if !diskIsFull || len(upgradeInstanceRequests) > 0 || volType == rdb.VolumeTypeLssd {
			upgradeInstanceRequests = append(upgradeInstanceRequests,
				rdb.UpgradeInstanceRequest{
					Region:     region,
					InstanceID: ID,
					NodeType:   types.ExpandStringPtr(d.Get("node_type")),
				})
		} else {
			return diag.Diagnostics{{
				Severity: diag.Error,
				Summary:  "Node type upgrade forbidden when disk is full",
				Detail:   "You cannot upgrade the node_type of an instance when it is in disk_full state. Please increase the volume_size_in_gb first.",
			}}
		}
	}

	// HA cluster
	if d.HasChange("is_ha_cluster") {
		upgradeInstanceRequests = append(upgradeInstanceRequests,
			rdb.UpgradeInstanceRequest{
				Region:     region,
				InstanceID: ID,
				EnableHa:   new(d.Get("is_ha_cluster").(bool)), //nolint:staticcheck // deprecated but still valid, will update in https://github.com/scaleway/terraform-provider-scaleway/issues/4272
			})
	}

	// If we are switching to local storage, we have to make sure that the node_type upgrade is done first
	if d.HasChange("volume_type") {
		wantedVolumeType := d.Get("volume_type")
		if wantedVolumeType == rdb.VolumeTypeLssd.String() {
			for i, req := range upgradeInstanceRequests {
				if req.NodeType != nil && i != 0 {
					upgradeInstanceRequests[0], upgradeInstanceRequests[i] = upgradeInstanceRequests[i], upgradeInstanceRequests[0]
				}
			}
		}
	}

	if d.HasChange("encryption_at_rest") {
		oldValue, newValue := d.GetChange("encryption_at_rest")

		if oldValue.(bool) && !newValue.(bool) {
			return diag.FromErr(errors.New("disabling encryption_at_rest is not supported once it has been enabled"))
		}

		upgradeInstanceRequests = append(upgradeInstanceRequests,
			rdb.UpgradeInstanceRequest{
				Region:           region,
				InstanceID:       ID,
				EnableEncryption: new(newValue.(bool)),
			})
	}

	if d.HasChange("engine") {
		oldEngine, newEngine := d.GetChange("engine")
		newEngineStr := newEngine.(string)

		targetVersionID := ""

		var availableVersions []string
		for _, version := range rdbInstance.UpgradableVersion {
			availableVersions = append(availableVersions, version.Name)
			if version.Name == newEngineStr {
				targetVersionID = version.ID

				break
			}
		}

		if targetVersionID == "" {
			return diag.FromErr(fmt.Errorf("engine version %s is not available for upgrade from %s. Available versions: %v",
				newEngineStr, oldEngine.(string), availableVersions))
		}

		upgradeInstanceRequests = append(upgradeInstanceRequests,
			rdb.UpgradeInstanceRequest{
				Region:     region,
				InstanceID: ID,
				MajorUpgradeWorkflow: &rdb.UpgradeInstanceRequestMajorUpgradeWorkflow{
					UpgradableVersionID: targetVersionID,
					WithEndpoints:       true,
				},
			})
	}

	for i := range upgradeInstanceRequests {
		_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}

		upgradedInstance, err := rdbAPI.UpgradeInstance(&upgradeInstanceRequests[i], scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		if upgradeInstanceRequests[i].MajorUpgradeWorkflow != nil && upgradedInstance.ID != ID {
			tflog.Info(ctx, fmt.Sprintf("Engine upgrade created new instance, updating ID from %s to %s", ID, upgradedInstance.ID))
			oldInstanceID := ID

			ID = upgradedInstance.ID
			if err := identity.SetRegionalIdentity(d, region, ID); err != nil {
				return diag.FromErr(err)
			}

			_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
			if err != nil && !httperrors.Is404(err) {
				return majorUpgradeTimeoutOrErr(err, region, ID, oldInstanceID)
			}

			if d.Get("is_ha_cluster").(bool) && !upgradedInstance.IsHaCluster {
				tflog.Info(ctx, "Re-enabling HA on upgraded instance "+ID)

				upgradedInstance, err = rdbAPI.UpgradeInstance(&rdb.UpgradeInstanceRequest{
					Region:     region,
					InstanceID: ID,
					EnableHa:   new(true), //nolint:staticcheck // deprecated but still valid, will update in https://github.com/scaleway/terraform-provider-scaleway/issues/4272
				}, scw.WithContext(ctx))
				if err != nil {
					return diag.FromErr(err)
				}

				_, err = waitForRDBInstance(ctx, rdbAPI, region, upgradedInstance.ID, d.Timeout(schema.TimeoutUpdate))
				if err != nil && !httperrors.Is404(err) {
					return majorUpgradeTimeoutOrErr(err, region, ID, oldInstanceID)
				}
			}

			if err := maintainACLDuringUpgrade(ctx, rdbAPI, region, oldInstanceID, ID); err != nil {
				tflog.Warn(ctx, fmt.Sprintf("Failed to maintain ACL during upgrade: %v", err))
			} else {
				tflog.Warn(ctx, "ACL rules were copied to the upgraded instance. Because the instance ID changed during the blue/green upgrade, dependent resources such as scaleway_rdb_acl may require a second terraform apply to reconcile their state.")
			}

			_, err = waitForRDBInstance(ctx, rdbAPI, region, oldInstanceID, d.Timeout(schema.TimeoutUpdate))
			if err != nil && !httperrors.Is404(err) {
				tflog.Warn(ctx, fmt.Sprintf("Old instance %s not ready for deletion: %v", oldInstanceID, err))
			} else {
				_, err = rdbAPI.DeleteInstance(&rdb.DeleteInstanceRequest{
					Region:     region,
					InstanceID: oldInstanceID,
				}, scw.WithContext(ctx))
				if err != nil && !httperrors.Is404(err) {
					tflog.Warn(ctx, fmt.Sprintf("Failed to delete old instance %s: %v", oldInstanceID, err))
				} else {
					_, err = rdbAPI.WaitForInstance(&rdb.WaitForInstanceRequest{
						Region:        region,
						InstanceID:    oldInstanceID,
						Timeout:       new(d.Timeout(schema.TimeoutUpdate)),
						RetryInterval: transport.DefaultWaitRetryInterval,
					}, scw.WithContext(ctx))
					if err != nil && !httperrors.Is404(err) {
						tflog.Warn(ctx, fmt.Sprintf("Error waiting for old instance %s deletion: %v", oldInstanceID, err))
					}
				}
			}
		} else {
			_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
			if err != nil && !httperrors.Is404(err) {
				return diag.FromErr(err)
			}
		}
	}

	////////////////////
	// Update instance
	////////////////////
	req := &rdb.UpdateInstanceRequest{
		Region:     region,
		InstanceID: ID,
	}

	if d.HasChange("name") {
		req.Name = types.ExpandStringPtr(d.Get("name"))
	}

	if d.HasChange("disable_backup") {
		req.IsBackupScheduleDisabled = new(d.Get("disable_backup").(bool))
	}

	if d.HasChange("backup_schedule_frequency") {
		req.BackupScheduleFrequency = new(uint32(d.Get("backup_schedule_frequency").(int)))
	}

	if d.HasChange("backup_schedule_retention") {
		req.BackupScheduleRetention = new(uint32(d.Get("backup_schedule_retention").(int)))
	}

	if d.HasChange("backup_same_region") {
		req.BackupSameRegion = types.ExpandBoolPtr(d.Get("backup_same_region"))
	}

	if d.HasChange("tags") {
		req.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
	}

	if d.HasChange("logs_policy") {
		policyRaw, exist := d.GetOk("logs_policy")
		if exist {
			req.LogsPolicy = expandInstanceLogsPolicy(policyRaw)
		}
	}

	_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = rdbAPI.UpdateInstance(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	////////////////////
	// Change settings
	////////////////////
	if d.HasChange("settings") {
		_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}

		_, err := rdbAPI.SetInstanceSettings(&rdb.SetInstanceSettingsRequest{
			InstanceID: ID,
			Region:     region,
			Settings:   expandInstanceSettings(d.Get("settings")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	////////////////////
	// Update user
	////////////////////
	if d.HasChange("password") || (d.HasChange("password_wo_version") && d.Get("password_wo_version").(int) > 0) {
		_, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}

		req := &rdb.UpdateUserRequest{
			Region:     region,
			InstanceID: ID,
			Name:       d.Get("user_name").(string),
		}

		if password, ok := d.GetOk("password"); ok {
			if d.HasChange("password") {
				// Check password field is being set (not just removed)
				req.Password = types.ExpandStringPtr(password)
			}
		} else if _, ok := d.GetOk("password_wo_version"); ok {
			if d.HasChange("password_wo_version") {
				req.Password = types.ExpandStringPtr(d.GetRawConfig().GetAttr("password_wo").AsString())
			}
		}

		_, err = rdbAPI.UpdateUser(req, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	////////////////////
	// Update endpoints
	////////////////////
	if d.HasChanges("private_network") {
		// retrieve state
		res, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}

		// delete old endpoint
		for _, e := range res.Endpoints {
			if e.PrivateNetwork != nil {
				err := rdbAPI.DeleteEndpoint(
					&rdb.DeleteEndpointRequest{
						EndpointID: e.ID, Region: region,
					},
					scw.WithContext(ctx))
				if err != nil {
					return diag.FromErr(err)
				}
			}
		}
		// retrieve state
		_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}
		// set new endpoint
		pn, pnExist := d.GetOk("private_network")
		if pnExist {
			ipamConfig, staticConfig := getIPConfigUpdate(d, "ip_net")

			privateEndpoints, diags := expandPrivateNetwork(pn, pnExist, ipamConfig, staticConfig)
			if diags.HasError() {
				return diags
			}

			for _, warning := range diags {
				tflog.Warn(ctx, warning.Detail)
			}

			for _, e := range privateEndpoints {
				_, err := rdbAPI.CreateEndpoint(
					&rdb.CreateEndpointRequest{Region: region, InstanceID: ID, EndpointSpec: e},
					scw.WithContext(ctx))
				if err != nil {
					return diag.FromErr(err)
				}
			}

			if _, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate)); err != nil {
				return diag.FromErr(err)
			}
		}
	}

	if d.HasChanges("public_exposition", "load_balancer") {
		// retrieve state
		res, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}

		_, lbExists := flattenLoadBalancer(res.Endpoints)
		wantPublic := d.Get("public_exposition").(bool)

		if !wantPublic && lbExists {
			if diags := deleteLoadBalancerEndpoints(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate)); diags.HasError() {
				return diags
			}
		} else if wantPublic && !lbExists {
			_, err := rdbAPI.CreateEndpoint(&rdb.CreateEndpointRequest{
				Region:       region,
				InstanceID:   ID,
				EndpointSpec: expandLoadBalancer(),
			}, scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}

			if _, err := waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutUpdate)); err != nil {
				return diag.FromErr(err)
			}
		}
	}

	return ResourceRdbInstanceRead(ctx, d, m)
}

func ResourceRdbInstanceDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	rdbAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	// We first wait in case the instance is in a transient state
	_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = rdbAPI.DeleteInstance(&rdb.DeleteInstanceRequest{
		Region:     region,
		InstanceID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	// Lastly wait in case the instance is in a transient state
	_, err = waitForRDBInstance(ctx, rdbAPI, region, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}
