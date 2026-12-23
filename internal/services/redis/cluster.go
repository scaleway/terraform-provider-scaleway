package redis

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ipamAPI "github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	"github.com/scaleway/scaleway-sdk-go/api/redis/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/cdf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/ipam"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/cluster.md
var clusterDescription string

func ResourceCluster() *schema.Resource {
	return &schema.Resource{
		Description:   clusterDescription,
		CreateContext: ResourceClusterCreate,
		ReadContext:   ResourceClusterRead,
		UpdateContext: ResourceClusterUpdate,
		DeleteContext: ResourceClusterDelete,
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultRedisClusterTimeout),
			Update:  schema.DefaultTimeout(defaultRedisClusterTimeout),
			Delete:  schema.DefaultTimeout(defaultRedisClusterTimeout),
			Default: schema.DefaultTimeout(defaultRedisClusterTimeout),
		},
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		SchemaVersion: 0,
		SchemaFunc:    clusterSchema,
		Identity:      identity.DefaultZonal(),
		CustomizeDiff: customdiff.All(
			cdf.LocalityCheck("private_network.#.id"),
			customizeDiffMigrateClusterSize(),
		),
	}
}

func clusterSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Name of the redis cluster",
		},
		"version": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Redis version of the cluster",
		},
		"node_type": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "Type of node to use for the cluster",
			DiffSuppressFunc: dsf.IgnoreCase,
		},
		"user_name": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Name of the user created when the cluster is created",
		},
		"password": {
			Type:          schema.TypeString,
			Sensitive:     true,
			Optional:      true,
			Description:   "Password of the user. Only one of `password` or `password_wo` should be specified.",
			ConflictsWith: []string{"password_wo"},
		},
		"password_wo": {
			Type:          schema.TypeString,
			Optional:      true,
			Sensitive:     true,
			Description:   "Password of the user in [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) mode. Only one of `password` or `password_wo` should be specified. `password_wo` will not be set in the Terraform state. To update the `password_wo`, you must also update the `password_wo_version`.",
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
		"tags": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "List of tags [\"tag1\", \"tag2\", ...] attached to a redis cluster",
		},
		"cluster_size": {
			Type:        schema.TypeInt,
			Optional:    true,
			Computed:    true,
			Description: "Number of nodes for the cluster.",
		},
		"tls_enabled": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Whether or not TLS is enabled.",
			ForceNew:    true,
		},
		"acl": {
			Type:          schema.TypeSet,
			Description:   "List of acl rules.",
			Optional:      true,
			ConflictsWith: []string{"private_network"},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Description: "ID of the rule (UUID format).",
						Computed:    true,
					},
					"ip": {
						Type:             schema.TypeString,
						Description:      "IPv4 network address of the rule in CIDR notation (IPv6 is not supported by the Scaleway API).",
						Required:         true,
						ValidateDiagFunc: verify.IsIPv4CIDR(),
					},
					"description": {
						Type:        schema.TypeString,
						Description: "Description of the rule.",
						Optional:    true,
						Computed:    true,
					},
				},
			},
		},
		"settings": {
			Type:        schema.TypeMap,
			Description: "Map of settings to define for the cluster.",
			Optional:    true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
		"private_network": {
			Type:          schema.TypeSet,
			Optional:      true,
			Description:   "Private network specs details",
			ConflictsWith: []string{"acl"},
			Set:           privateNetworkSetHash,
			DiffSuppressFunc: func(k, oldValue, newValue string, _ *schema.ResourceData) bool {
				// Check if the key is for the 'id' attribute
				if strings.HasSuffix(k, "id") {
					return locality.ExpandID(oldValue) == locality.ExpandID(newValue)
				}
				// For all other attributes, don't suppress the diff
				return false
			},
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:             schema.TypeString,
						Required:         true,
						ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
						Description:      "UUID of the private network to be connected to the cluster",
					},
					"service_ips": {
						Type:     schema.TypeList,
						Optional: true,
						Computed: true,
						Elem: &schema.Schema{
							Type:             schema.TypeString,
							ValidateDiagFunc: verify.IsIPv4CIDR(),
						},
						Description: "List of IPv4 addresses of the private network in CIDR notation (IPv6 is not supported by the Scaleway API)",
					},
					// computed
					"endpoint_id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "UUID of the endpoint to be connected to the cluster",
					},
					"port": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "TCP port of the endpoint",
					},
					"ips": {
						Type: schema.TypeList,
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
						Computed:    true,
						Description: "List of IPv4 addresses of the endpoint",
					},
					"zone": zonal.ComputedSchema(),
				},
			},
		},
		// Computed
		"public_network": {
			Type:        schema.TypeList,
			Optional:    true,
			Computed:    true,
			MaxItems:    1,
			Description: "Public network specs details",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Optional:    true,
						Description: "UUID of the public network to be connected to the cluster",
					},
					"port": {
						Type:        schema.TypeInt,
						Optional:    true,
						Computed:    true,
						Description: "TCP port of the endpoint",
					},
					"ips": {
						Type:        schema.TypeList,
						Description: "List of IPv4 addresses of the endpoint",
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
						Optional: true,
						Computed: true,
					},
				},
			},
		},
		"private_ips": {
			Type:        schema.TypeList,
			Computed:    true,
			Optional:    true,
			Description: "List of private IPv4 addresses associated with the resource",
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
		"certificate": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "public TLS certificate used by redis cluster, empty if tls is disabled",
		},
		"connection_string": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "Redis connection URI for the first reachable endpoint (public is preferred over private). Uses scheme `rediss` when TLS is enabled. Database index is always `0`. When a password is available in state, userinfo includes `user_name` and the password (Redis ACL). When `password_wo` is used, the password is omitted because it is not stored in state.",
		},
		"created_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the creation of the Redis cluster",
		},
		"updated_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the last update of the Redis cluster",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the Redis cluster",
		},
		// Common
		"zone":       zonal.Schema(),
		"project_id": account.ProjectIDSchema(),
	}
}

func customizeDiffMigrateClusterSize() schema.CustomizeDiffFunc {
	return func(_ context.Context, diff *schema.ResourceDiff, _ any) error {
		oldSizeRaw, newSizeRaw := diff.GetChange("cluster_size")
		oldSize, _ := oldSizeRaw.(int)
		newSize, _ := newSizeRaw.(int)

		if oldSize == 1 && newSize != 1 || newSize < oldSize {
			return diff.ForceNew("cluster_size")
		}

		return nil
	}
}

func ResourceClusterCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	redisAPI, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var password string
	if _, ok := d.GetOk("password_wo_version"); ok {
		password = d.GetRawConfig().GetAttr("password_wo").AsString()
	} else {
		// If `password` is not set, it will be set as the default empty string
		password = d.Get("password").(string)
	}

	createReq := &redis.CreateClusterRequest{
		Zone:      zone,
		ProjectID: d.Get("project_id").(string),
		Name:      types.ExpandOrGenerateString(d.Get("name"), "redis"),
		Version:   d.Get("version").(string),
		NodeType:  d.Get("node_type").(string),
		UserName:  d.Get("user_name").(string),
		Password:  password,
	}

	tags, tagsExist := d.GetOk("tags")
	if tagsExist {
		createReq.Tags = types.ExpandStrings(tags)
	}

	clusterSize, clusterSizeExist := d.GetOk("cluster_size")
	if clusterSizeExist {
		createReq.ClusterSize = new(int32(clusterSize.(int)))
	}

	tlsEnabled, tlsEnabledExist := d.GetOk("tls_enabled")
	if tlsEnabledExist {
		createReq.TLSEnabled = tlsEnabled.(bool)
	}

	aclRules, aclRulesExist := d.GetOk("acl")
	if aclRulesExist {
		rules, err := expandACLSpecs(aclRules)
		if err != nil {
			return diag.FromErr(err)
		}

		createReq.ACLRules = rules
	}

	settings, settingsExist := d.GetOk("settings")
	if settingsExist {
		createReq.ClusterSettings = expandSettings(settings)
	}

	pn, pnExists := d.GetOk("private_network")
	if pnExists {
		pnSpecs, err := expandPrivateNetwork(pn.(*schema.Set).List())
		if err != nil {
			return diag.FromErr(err)
		}

		createReq.Endpoints = pnSpecs
	}

	res, err := redisAPI.CreateCluster(createReq, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	if err := identity.SetZonalIdentity(d, res.Zone, res.ID); err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForCluster(ctx, redisAPI, zone, res.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceClusterRead(ctx, d, m)
}

// readClusterIntoState fetches the cluster and sets state without calling identity.SetZonalIdentity.
// Use this for data sources which do not have Identity schema.
func readClusterIntoState(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	redisAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	getReq := &redis.GetClusterRequest{
		Zone:      zone,
		ClusterID: ID,
	}

	cluster, err := redisAPI.GetCluster(getReq, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	return setClusterState(ctx, d, redisAPI, zone, cluster, m)
}

func setClusterState(ctx context.Context, d *schema.ResourceData, redisAPI *redis.API, zone scw.Zone, cluster *redis.Cluster, m any) diag.Diagnostics {
	userName := cluster.UserName
	if v, ok := d.GetOk("user_name"); ok {
		userName = v.(string)
	}

	_ = d.Set("name", cluster.Name)
	_ = d.Set("node_type", cluster.NodeType)
	_ = d.Set("user_name", userName)
	// Only set password if password_wo is not being used
	if _, ok := d.GetOk("password_wo_version"); !ok {
		_ = d.Set("password", d.Get("password").(string))
	}

	_ = d.Set("zone", cluster.Zone.String())
	_ = d.Set("project_id", cluster.ProjectID)
	_ = d.Set("version", cluster.Version)
	_ = d.Set("cluster_size", int(cluster.ClusterSize))
	_ = d.Set("tls_enabled", cluster.TLSEnabled)
	_ = d.Set("created_at", cluster.CreatedAt.Format(time.RFC3339))
	_ = d.Set("updated_at", cluster.UpdatedAt.Format(time.RFC3339))
	_ = d.Set("srn", cluster.Srn)
	_ = d.Set("acl", flattenACLs(cluster.ACLRules))
	_ = d.Set("settings", flattenSettings(cluster.ClusterSettings))

	if len(cluster.Tags) > 0 {
		_ = d.Set("tags", cluster.Tags)
	}

	// set endpoints
	allPrivateIPs := []map[string]any(nil)
	diags := diag.Diagnostics{}
	authorized := true

	pnI, pnExists := flattenPrivateNetwork(cluster.Endpoints)
	if pnExists {
		_ = d.Set("private_network", pnI)

		// Read private IPs if possible
		region, err := zone.Region()
		if err != nil {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Unable to get cluster's private IPs",
				Detail:   err.Error(),
			})
		} else {
			resourceType := ipamAPI.ResourceTypeRedisCluster
			privateNetworkIDs := []string(nil)

			for _, endpoint := range cluster.Endpoints {
				if endpoint.PrivateNetwork != nil {
					privateNetworkIDs = append(privateNetworkIDs, endpoint.PrivateNetwork.ID)
				}
			}

			for _, privateNetworkID := range privateNetworkIDs {
				opts := &ipam.GetResourcePrivateIPsOptions{
					ResourceType:     &resourceType,
					PrivateNetworkID: &privateNetworkID,
					ResourceID:       &cluster.ID,
					ProjectID:        &cluster.ProjectID,
				}

				privateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, region, opts)

				switch {
				case err == nil:
					allPrivateIPs = append(allPrivateIPs, privateIPs...)
				case httperrors.Is403(err):
					authorized = false

					diags = append(diags, diag.Diagnostic{
						Severity:      diag.Warning,
						Summary:       "Unauthorized to read cluster's private IPs, please check your IAM permissions",
						Detail:        err.Error(),
						AttributePath: cty.GetAttrPath("private_ips"),
					})
				default:
					diags = append(diags, diag.Diagnostic{
						Severity:      diag.Warning,
						Summary:       fmt.Sprintf("Unable to get private IPs for cluster %q", cluster.Name),
						Detail:        err.Error(),
						AttributePath: cty.GetAttrPath("private_ips"),
					})
				}

				if !authorized {
					break
				}
			}
		}
	}

	if authorized {
		_ = d.Set("private_ips", allPrivateIPs)
	}

	_ = d.Set("public_network", flattenPublicNetwork(cluster.Endpoints))

	if cluster.TLSEnabled {
		certificate, err := redisAPI.GetClusterCertificate(&redis.GetClusterCertificateRequest{
			Zone:      zone,
			ClusterID: cluster.ID,
		})
		if err != nil {
			return append(diags, diag.FromErr(fmt.Errorf("failed to fetch cluster certificate: %w", err))...)
		}

		certificateContent, err := io.ReadAll(certificate.Content)
		if err != nil {
			return append(diags, diag.FromErr(fmt.Errorf("failed to read cluster certificate: %w", err))...)
		}

		_ = d.Set("certificate", string(certificateContent))
	} else {
		_ = d.Set("certificate", "")
	}

	connPassword := ""
	if _, ok := d.GetOk("password_wo_version"); !ok {
		connPassword = d.Get("password").(string)
	}

	_ = d.Set("connection_string", ConnectionString(cluster.Endpoints, userName, connPassword, cluster.TLSEnabled))

	return diags
}

func ResourceClusterRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	redisAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	getReq := &redis.GetClusterRequest{
		Zone:      zone,
		ClusterID: ID,
	}

	cluster, err := redisAPI.GetCluster(getReq, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	if err := identity.SetZonalIdentity(d, zone, cluster.ID); err != nil {
		return diag.FromErr(err)
	}

	return setClusterState(ctx, d, redisAPI, zone, cluster, m)
}

func ResourceClusterUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	redisAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	req := &redis.UpdateClusterRequest{
		Zone:      zone,
		ClusterID: ID,
	}

	if d.HasChange("name") {
		req.Name = types.ExpandStringPtr(d.Get("name"))
	}

	if d.HasChange("user_name") {
		req.UserName = types.ExpandStringPtr(d.Get("user_name"))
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

	if d.HasChange("tags") {
		req.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
	}

	if d.HasChange("acl") {
		diagnostics := updateACL(ctx, d, redisAPI, zone, ID)
		if diagnostics != nil {
			return diagnostics
		}
	}

	if d.HasChange("settings") {
		diagnostics := updateSettings(ctx, d, redisAPI, zone, ID)
		if diagnostics != nil {
			return diagnostics
		}
	}

	_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = redisAPI.UpdateCluster(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	migrateClusterRequests := []redis.MigrateClusterRequest(nil)
	if d.HasChange("cluster_size") {
		migrateClusterRequests = append(migrateClusterRequests, redis.MigrateClusterRequest{
			Zone:        zone,
			ClusterID:   ID,
			ClusterSize: new(uint32(d.Get("cluster_size").(int))),
		})
	}

	if d.HasChange("version") {
		migrateClusterRequests = append(migrateClusterRequests, redis.MigrateClusterRequest{
			Zone:      zone,
			ClusterID: ID,
			Version:   types.ExpandStringPtr(d.Get("version")),
		})
	}

	if d.HasChange("node_type") {
		migrateClusterRequests = append(migrateClusterRequests, redis.MigrateClusterRequest{
			Zone:      zone,
			ClusterID: ID,
			NodeType:  types.ExpandStringPtr(d.Get("node_type")),
		})
	}

	for i := range migrateClusterRequests {
		_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}

		_, err = redisAPI.MigrateCluster(&migrateClusterRequests[i], scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}
	}

	if d.HasChanges("private_network") {
		diagnostics := ResourceClusterUpdateEndpoints(ctx, d, redisAPI, zone, ID)
		if diagnostics != nil {
			return diagnostics
		}
	}

	_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceClusterRead(ctx, d, m)
}

func updateACL(ctx context.Context, d *schema.ResourceData, redisAPI *redis.API, zone scw.Zone, clusterID string) diag.Diagnostics {
	rules, err := expandACLSpecs(d.Get("acl"))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = redisAPI.SetACLRules(&redis.SetACLRulesRequest{
		Zone:      zone,
		ClusterID: clusterID,
		ACLRules:  rules,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func updateSettings(ctx context.Context, d *schema.ResourceData, redisAPI *redis.API, zone scw.Zone, clusterID string) diag.Diagnostics {
	settings := expandSettings(d.Get("settings"))

	_, err := redisAPI.SetClusterSettings(&redis.SetClusterSettingsRequest{
		Zone:      zone,
		ClusterID: clusterID,
		Settings:  settings,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func ResourceClusterUpdateEndpoints(ctx context.Context, d *schema.ResourceData, redisAPI *redis.API, zone scw.Zone, clusterID string) diag.Diagnostics {
	// retrieve state
	cluster, err := waitForCluster(ctx, redisAPI, zone, clusterID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	// get new desired state of endpoints
	rawNewEndpoints := d.Get("private_network")

	newEndpoints, err := expandPrivateNetwork(rawNewEndpoints.(*schema.Set).List())
	if err != nil {
		return diag.FromErr(err)
	}

	if len(newEndpoints) == 0 {
		newEndpoints = append(newEndpoints, &redis.EndpointSpec{
			PublicNetwork: &redis.EndpointSpecPublicNetworkSpec{},
		})
	}
	// send request
	_, err = redisAPI.SetEndpoints(&redis.SetEndpointsRequest{
		Zone:      cluster.Zone,
		ClusterID: cluster.ID,
		Endpoints: newEndpoints,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForCluster(ctx, redisAPI, zone, clusterID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func ResourceClusterDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	redisAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = redisAPI.DeleteCluster(&redis.DeleteClusterRequest{
		Zone:      zone,
		ClusterID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForCluster(ctx, redisAPI, zone, ID, d.Timeout(schema.TimeoutDelete))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}
