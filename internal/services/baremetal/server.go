package baremetal

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/scaleway/scaleway-sdk-go/api/baremetal/v1"
	baremetalV3 "github.com/scaleway/scaleway-sdk-go/api/baremetal/v3"
	ipamAPI "github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	sdkValidation "github.com/scaleway/scaleway-sdk-go/validation"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/cdf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/ipam"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/baremetal_server_resource.md
var serverResourceDescription string

func ResourceServer() *schema.Resource {
	return &schema.Resource{
		Description:   serverResourceDescription,
		CreateContext: ResourceServerCreate,
		ReadContext:   ResourceServerRead,
		UpdateContext: ResourceServerUpdate,
		DeleteContext: ResourceServerDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		SchemaVersion: 0,
		Timeouts: &schema.ResourceTimeout{
			Default: schema.DefaultTimeout(defaultServerTimeout),
			Create:  schema.DefaultTimeout(defaultServerTimeout),
			Update:  schema.DefaultTimeout(defaultServerTimeout),
			Delete:  schema.DefaultTimeout(defaultServerTimeout),
		},
		SchemaFunc: serverSchema,
		CustomizeDiff: customdiff.Sequence(
			customDiffOffer(),
			cdf.LocalityCheck("private_network.#.id"),
			customDiffPrivateNetworkOption(),
		),
	}
}

func serverSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Name of the server",
		},
		"hostname": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Hostname of the server",
		},
		"offer": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "ID or name of the server offer",
			ValidateDiagFunc: verify.IsUUIDOrNameOffer(),
			DiffSuppressFunc: func(_, oldValue, newValue string, d *schema.ResourceData) bool {
				// remove the locality from the IDs when checking diff
				if locality.ExpandID(newValue) == locality.ExpandID(oldValue) {
					return true
				}
				// if the offer was provided by name
				offerName, ok := d.GetOk("offer_name")

				return ok && newValue == offerName
			},
		},
		"offer_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "ID of the server offer",
		},
		"offer_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Name of the server offer",
		},
		"os": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The base image of the server",
			DiffSuppressFunc: dsf.Locality,
			ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		},
		"os_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The base image name of the server",
		},
		"ssh_key_ids": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type:             schema.TypeString,
				ValidateDiagFunc: verify.IsUUID(),
			},
			Optional: true,
			Description: `Array of SSH key IDs allowed to SSH to the server

**NOTE** : If you are attempting to update your SSH key IDs, it will induce the reinstall of your server. 
If this behaviour is wanted, please set 'reinstall_on_ssh_key_changes' argument to true.`,
		},
		"user": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "User used for the installation.",
		},
		"password": {
			Type:          schema.TypeString,
			Optional:      true,
			Sensitive:     true,
			Description:   "Password used for the installation. Only one of `password` or `password_wo` should be specified.",
			ConflictsWith: []string{"password_wo"},
		},
		"password_wo": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Password used for the installation in [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) mode. Only one of `password` or `password_wo` should be specified. `password_wo` will not be set in the Terraform state. To update the `password_wo`, you must also update the `password_wo_version`.",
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
		"service_user": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "User used for the service to install.",
		},
		"service_password": {
			Type:          schema.TypeString,
			Optional:      true,
			Sensitive:     true,
			Description:   "Password used for the service to install. Only one of `service_password` or `service_password_wo` should be specified.",
			ConflictsWith: []string{"service_password_wo"},
		},
		"service_password_wo": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Password used for the service to install in [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) mode. Only one of `service_password` or `service_password_wo` should be specified. `service_password_wo` will not be set in the Terraform state. To update the `service_password_wo`, you must also update the `service_password_wo_version`.",
			WriteOnly:     true,
			ConflictsWith: []string{"service_password"},
			RequiredWith:  []string{"service_password_wo_version"},
		},
		"service_password_wo_version": {
			Type:         schema.TypeInt,
			Optional:     true,
			Description:  "The version of the [write-only](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/guides/using-write-only-arguments) service password. To update the `service_password_wo`, you must also update the `service_password_wo_version`.",
			RequiredWith: []string{"service_password_wo"},
		},
		"reinstall_on_config_changes": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "If True, this boolean allows to reinstall the server on SSH key IDs, user or password changes",
		},
		"install_config_afterward": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "If True, this boolean allows to create a server without the install config if you want to provide it later",
		},
		"description": {
			Type:         schema.TypeString,
			Optional:     true,
			ValidateFunc: validation.StringLenBetween(0, 255),
			Description:  "Some description to associate to the server, max 255 characters",
		},
		"protected": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "If true, the baremetal server is protected against accidental deletion via the Scaleway API.",
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Computed:    true,
			Description: "Array of tags to associate with the server",
		},
		"zone":            zonal.Schema(),
		"organization_id": account.OrganizationIDSchema(),
		"project_id":      account.ProjectIDSchema(),
		"ips": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "IP addresses attached to the server.",
			Elem:        ResourceServerIP(),
		},
		"ipv4": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "IPv4 addresses attached to the server",
			Elem:        ResourceServerIP(),
		},
		"ipv6": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "IPv6 addresses attached to the server",
			Elem:        ResourceServerIP(),
		},
		"domain": {
			Type:        schema.TypeString,
			Description: "Domain associated with the server",
			Computed:    true,
		},
		"options": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "The options to enable on server. Retrieving them using the scaleway_baremetal_option datasource is highly recommended.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:             schema.TypeString,
						Description:      "IDs of the options",
						Required:         true,
						DiffSuppressFunc: dsf.Locality,
					},
					"expires_at": {
						Type:             schema.TypeString,
						Description:      "Auto expire the option after this date",
						Optional:         true,
						Computed:         true,
						ValidateDiagFunc: verify.IsDate(),
						DiffSuppressFunc: dsf.TimeRFC3339,
					},
					// computed
					"name": {
						Type:        schema.TypeString,
						Description: "name of the option",
						Computed:    true,
					},
				},
			},
		},
		"private_network": {
			Type:        schema.TypeSet,
			Optional:    true,
			Set:         privateNetworkSetHash,
			Description: "The private networks to attach to the server. Requires an option with the private_network attribute to be enabled.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:             schema.TypeString,
						Description:      "The ID of the private network to associate with the server",
						Required:         true,
						ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
						StateFunc: func(i any) string {
							return locality.ExpandID(i.(string))
						},
					},
					"mapping_id": {
						Type:        schema.TypeString,
						Description: "The ID of the Server-to-Private Network mapping",
						Computed:    true,
					},
					"ipam_ip_ids": {
						Type:     schema.TypeList,
						Optional: true,
						Computed: true,
						Elem: &schema.Schema{
							Type:             schema.TypeString,
							ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
						},
						Description: "List of IPAM IP IDs to attach to the server",
					},
					// computed
					"vlan": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "The VLAN ID associated to the private network",
					},
					"status": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The private network status",
					},
					"created_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the creation of the private network",
					},
					"updated_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the last update of the private network",
					},
				},
			},
		},
		"partitioning": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The partitioning schema in json format",
		},
		"private_ips": {
			Type:        schema.TypeList,
			Computed:    true,
			Optional:    true,
			Description: "List of private IPv4 and IPv6 addresses associated with the resource",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"id": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The ID of the IP address resource",
					},
					"address": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The private IP address",
					},
				},
			},
		},
		"cloud_init": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			Description:  "Configuration data to pass to cloud-init such as a YAML cloud config data or a user-data script",
			ValidateFunc: validation.StringLenBetween(0, 127998),
		},
		"commitment_period": {
			Type:             schema.TypeString,
			Optional:         true,
			Computed:         true,
			ValidateDiagFunc: verify.ValidateEnum[baremetal.CommitmentPeriod](),
			Description:      "The commitment period for the server (e.g. `one_month`, `six_months`, `one_year`, `two_years`, `three_year`). Requires a monthly offer.",
		},
		"auto_renewable_commitment": {
			Type:     schema.TypeBool,
			Optional: true,
			Default:  true,
			Description: "If false, disables auto-renewal: the commitment ends at `commitment_end_date` instead of being renewed. " +
				"No deletion is planned by Terraform — the server and its attached private networks stay active until `commitment_end_date`. " +
				"Termination at the end of the commitment period is then handled by the Scaleway API. " +
				"Set it back to `true` before `commitment_end_date` to re-enable auto-renewal.",
		},
		"commitment_end_date": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time when the current server commitment ends.",
		},
		"termination_scheduled": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether termination has already been scheduled for the end of the commitment period.",
		},
	}
}

func ResourceServerIP() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The ID of the IPv6",
			},
			"version": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The version of the IPv6",
			},
			"address": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The IPv6 address",
			},
			"reverse": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The Reverse of the IPv6",
			},
		},
	}
}

func ResourceServerCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	privateNetworkAPI, _, err := newPrivateNetworkAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	offerID := zonal.ExpandID(d.Get("offer"))
	if !sdkValidation.IsUUID(offerID.ID) {
		o, err := api.GetOfferByName(&baremetal.GetOfferByNameRequest{
			OfferName: offerID.ID,
			Zone:      zone,
		})
		if err != nil {
			return diag.FromErr(err)
		}

		offerID = zonal.NewID(zone, o.ID)
	}

	req := &baremetal.CreateServerRequest{
		Zone:        zone,
		Name:        types.ExpandOrGenerateString(d.Get("name"), "bm"),
		ProjectID:   types.ExpandStringPtr(d.Get("project_id")),
		Description: d.Get("description").(string),
		OfferID:     offerID.ID,
		Tags:        types.ExpandStrings(d.Get("tags")),
		Protected:   d.Get("protected").(bool),
	}

	if commitment, ok := d.GetOk("commitment_period"); ok {
		// TODO: should we check if monthly offer or we assume it's API jobs to check
		req.CommitmentPeriod = baremetal.CommitmentPeriod(commitment.(string))
	}

	if cloudInit, ok := d.GetOk("cloud_init"); ok {
		req.UserData = new([]byte(cloudInit.(string)))
	}

	if !d.Get("install_config_afterward").(bool) {
		if diags := validateInstallConfig(ctx, d, m); len(diags) > 0 {
			return diags
		}

		var password string
		if _, ok := d.GetOk("password_wo_version"); ok {
			password = d.GetRawConfig().GetAttr("password_wo").AsString()
		} else {
			password = d.Get("password").(string)
		}

		var servicePassword string
		if _, ok := d.GetOk("service_password_wo_version"); ok {
			servicePassword = d.GetRawConfig().GetAttr("service_password_wo").AsString()
		} else {
			servicePassword = d.Get("service_password").(string)
		}

		req.Install = &baremetal.CreateServerRequestInstall{
			OsID:            zonal.ExpandID(d.Get("os")).ID,
			Hostname:        d.Get("hostname").(string),
			SSHKeyIDs:       types.ExpandStrings(d.Get("ssh_key_ids")),
			User:            types.ExpandStringPtr(d.Get("user")),
			Password:        types.ExpandStringPtr(password),
			ServicePassword: types.ExpandStringPtr(servicePassword),
			ServiceUser:     types.ExpandStringPtr(d.Get("service_user")),
		}

		partitioningSchema := baremetal.Schema{}

		if file, ok := d.Get("partitioning").(string); ok && file != "" {
			err = json.Unmarshal([]byte(file), &partitioningSchema, json.RejectUnknownMembers(true))
			if err != nil {
				return diag.FromErr(err)
			}

			req.Install.PartitioningSchema = &partitioningSchema
		}
	}

	server, err := api.CreateServer(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(zonal.NewID(server.Zone, server.ID).String())

	if d.Get("install_config_afterward").(bool) {
		_, err = waitForServer(ctx, api, zone, server.ID, d.Timeout(schema.TimeoutCreate))
	} else {
		_, err = waitForServerInstall(ctx, api, zone, server.ID, d.Timeout(schema.TimeoutCreate))
	}

	if err != nil {
		return diag.FromErr(err)
	}

	options, optionsExist := d.GetOk("options")
	if optionsExist {
		opSpecs, err := expandOptions(options)
		if err != nil {
			return diag.FromErr(err)
		}

		for i := range opSpecs {
			_, err = api.AddOptionServer(&baremetal.AddOptionServerRequest{
				Zone:      server.Zone,
				ServerID:  server.ID,
				OptionID:  opSpecs[i].ID,
				ExpiresAt: opSpecs[i].ExpiresAt,
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	privateNetworkIDs, pnExist := d.GetOk("private_network")
	if pnExist {
		createBaremetalPrivateNetworkRequest := &baremetalV3.PrivateNetworkAPISetServerPrivateNetworksRequest{
			Zone:                       zone,
			ServerID:                   server.ID,
			PerPrivateNetworkIpamIPIDs: expandPrivateNetworks(privateNetworkIDs),
		}

		baremetalPrivateNetwork, err := privateNetworkAPI.SetServerPrivateNetworks(
			createBaremetalPrivateNetworkRequest,
			scw.WithContext(ctx),
		)
		if err != nil {
			return diag.FromErr(err)
		}

		_, err = waitForServerPrivateNetwork(ctx, privateNetworkAPI, zone, baremetalPrivateNetwork.ServerPrivateNetworks[0].ServerID, d.Timeout(schema.TimeoutCreate))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}
	}

	if !d.Get("auto_renewable_commitment").(bool) {
		createdServer, err := api.GetServer(&baremetal.GetServerRequest{
			Zone:     server.Zone,
			ServerID: server.ID,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		if !hasActiveCommitment(createdServer) {
			return diag.Diagnostics{
				{
					Severity:      diag.Error,
					Summary:       "Cannot set `auto_renewable_commitment = false` on an uncommitted server",
					Detail:        "This server is billed hourly or has no active commitment end date. Remove `auto_renewable_commitment = false` for hourly servers.",
					AttributePath: cty.GetAttrPath("auto_renewable_commitment"),
				},
			}
		}

		_, err = api.UpdateServerCommitment(&baremetal.UpdateServerCommitmentRequest{
			AutoRenewal: d.Get("auto_renewable_commitment").(bool),
			ServerID:    server.ID,
			Zone:        zone,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceServerRead(ctx, d, m)
}

func ResourceServerRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zonedID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	privateNetworkAPI, _, err := newPrivateNetworkAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	server, err := api.GetServer(&baremetal.GetServerRequest{
		Zone:     zonedID.Zone,
		ServerID: zonedID.ID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	offer, err := api.GetOffer(&baremetal.GetOfferRequest{
		Zone:    server.Zone,
		OfferID: server.OfferID,
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	var os *baremetal.OS
	if server.Install != nil {
		os, err = api.GetOS(&baremetal.GetOSRequest{
			Zone: server.Zone,
			OsID: server.Install.OsID,
		})
		if err != nil {
			return diag.FromErr(err)
		}
	}

	_ = d.Set("name", server.Name)
	_ = d.Set("zone", server.Zone.String())
	_ = d.Set("organization_id", server.OrganizationID)
	_ = d.Set("project_id", server.ProjectID)
	_ = d.Set("offer_id", zonal.NewIDString(server.Zone, offer.ID))
	_ = d.Set("offer_name", offer.Name)
	_ = d.Set("offer", zonal.NewIDString(server.Zone, offer.ID))
	_ = d.Set("tags", server.Tags)
	_ = d.Set("domain", server.Domain)
	_ = d.Set("ips", flattenIPs(server.IPs))
	_ = d.Set("ipv4", flattenIPv4s(server.IPs))
	_ = d.Set("ipv6", flattenIPv6s(server.IPs))

	_ = d.Set("protected", server.Protected)
	if server.Commitment != nil {
		_ = d.Set("commitment_period", server.Commitment.Period)
		_ = d.Set("commitment_end_date", types.FlattenTime(server.Commitment.EndAt))
		_ = d.Set("auto_renewable_commitment", server.Commitment.AutoRenewal)
	}

	if server.ScheduledDeletion {
		_ = d.Set("termination_scheduled", server.ScheduledDeletion)
	}

	var cloudInit string
	if server.UserData != nil {
		cloudInit = string(*server.UserData)
	}

	_ = d.Set("cloud_init", cloudInit)

	if server.Install != nil {
		_ = d.Set("os", zonal.NewIDString(server.Zone, os.ID))
		_ = d.Set("os_name", os.Name)
		_ = d.Set("ssh_key_ids", server.Install.SSHKeyIDs)
		_ = d.Set("user", server.Install.User)
		_ = d.Set("service_user", server.Install.ServiceUser)
	}

	_ = d.Set("description", server.Description)
	_ = d.Set("options", flattenOptions(server.Zone, server.Options))

	listPrivateNetworks, err := privateNetworkAPI.ListServerPrivateNetworks(&baremetalV3.PrivateNetworkAPIListServerPrivateNetworksRequest{
		Zone:     server.Zone,
		ServerID: &server.ID,
	})
	if err != nil {
		return diag.FromErr(fmt.Errorf("failed to list server's private networks: %w", err))
	}

	pnRegion, err := server.Zone.Region()
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("private_network", flattenPrivateNetworks(pnRegion, listPrivateNetworks.ServerPrivateNetworks))

	privateNetworkIDs := make([]string, 0, listPrivateNetworks.TotalCount)
	for _, pn := range listPrivateNetworks.ServerPrivateNetworks {
		privateNetworkIDs = append(privateNetworkIDs, pn.PrivateNetworkID)
	}

	// Read private IPs if possible
	allPrivateIPs := make([]map[string]any, 0, listPrivateNetworks.TotalCount)
	diags := diag.Diagnostics{}

	for _, privateNetworkID := range privateNetworkIDs {
		opts := &ipam.GetResourcePrivateIPsOptions{
			ResourceType:     new(ipamAPI.ResourceTypeBaremetalPrivateNic),
			PrivateNetworkID: &privateNetworkID,
			ProjectID:        &server.ProjectID,
		}

		privateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, pnRegion, opts)

		switch {
		case err == nil:
			allPrivateIPs = append(allPrivateIPs, privateIPs...)
		case httperrors.Is403(err):
			return append(diags, diag.Diagnostic{
				Severity:      diag.Warning,
				Summary:       "Unauthorized to read server's private IPs, please check your IAM permissions",
				Detail:        err.Error(),
				AttributePath: cty.GetAttrPath("private_ips"),
			})
		default:
			diags = append(diags, diag.Diagnostic{
				Severity:      diag.Warning,
				Summary:       fmt.Sprintf("Unable to get private IPs for server %s (pn_id: %s)", server.ID, privateNetworkID),
				Detail:        err.Error(),
				AttributePath: cty.GetAttrPath("private_ips"),
			})
		}
	}

	_ = d.Set("private_ips", allPrivateIPs)

	return diags
}

//gocyclo:ignore
func ResourceServerUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zonedID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	privateNetworkAPI, zone, err := newPrivateNetworkAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	server, err := api.GetServer(&baremetal.GetServerRequest{
		Zone:     zonedID.Zone,
		ServerID: zonedID.ID,
	})
	if err != nil {
		return diag.FromErr(err)
	}

	serverGetOptionIDs := append([]*baremetal.ServerOption(nil), server.Options...)

	if d.HasChange("offer") {
		ServerID := regional.ExpandID(server.ID)

		_, err = api.MigrateServerToMonthlyOffer(&baremetal.MigrateServerToMonthlyOfferRequest{
			Zone:     zonedID.Zone,
			ServerID: ServerID.ID,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		_, err := api.WaitForServer(&baremetal.WaitForServerRequest{
			Zone:          zonedID.Zone,
			ServerID:      ServerID.ID,
			RetryInterval: transport.DefaultWaitRetryInterval,
		})
		if err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("options") {
		options, err := expandOptions(d.Get("options"))
		if err != nil {
			return diag.FromErr(err)
		}

		optionsToDelete := compareOptions(options, serverGetOptionIDs)
		for i := range optionsToDelete {
			_, err = api.DeleteOptionServer(&baremetal.DeleteOptionServerRequest{
				Zone:     server.Zone,
				ServerID: server.ID,
				OptionID: optionsToDelete[i].ID,
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}

		_, err = waitForServerOptions(ctx, api, zonedID.Zone, zonedID.ID, d.Timeout(schema.TimeoutDelete))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}

		optionsToAdd := compareOptions(serverGetOptionIDs, options)
		for i := range optionsToAdd {
			_, err = api.AddOptionServer(&baremetal.AddOptionServerRequest{
				Zone:      server.Zone,
				ServerID:  server.ID,
				OptionID:  optionsToAdd[i].ID,
				ExpiresAt: optionsToAdd[i].ExpiresAt,
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	if d.HasChange("private_network") {
		privateNetworks := d.Get("private_network")

		updateBaremetalPrivateNetworkRequest := &baremetalV3.PrivateNetworkAPISetServerPrivateNetworksRequest{
			Zone:                       zone,
			ServerID:                   server.ID,
			PerPrivateNetworkIpamIPIDs: expandPrivateNetworks(privateNetworks),
		}

		baremetalPrivateNetwork, err := privateNetworkAPI.SetServerPrivateNetworks(
			updateBaremetalPrivateNetworkRequest,
			scw.WithContext(ctx),
		)
		if err != nil {
			return diag.FromErr(err)
		}

		if baremetalPrivateNetwork.ServerPrivateNetworks != nil {
			_, err = waitForServerPrivateNetwork(ctx, privateNetworkAPI, zone, baremetalPrivateNetwork.ServerPrivateNetworks[0].ServerID, d.Timeout(schema.TimeoutUpdate))
			if err != nil && !httperrors.Is404(err) {
				return diag.FromErr(err)
			}
		}
	}

	req := &baremetal.UpdateServerRequest{
		Zone:     zonedID.Zone,
		ServerID: zonedID.ID,
	}

	hasChanged := false

	if d.HasChange("cloud_init") {
		cloudInit, _ := d.Get("cloud_init").(string)
		req.UserData = new([]byte(cloudInit))
		hasChanged = true
	}

	if d.HasChange("name") {
		req.Name = types.ExpandUpdatedStringPtr(d.Get("name"))
		hasChanged = true
	}

	if d.HasChange("description") {
		req.Description = types.ExpandUpdatedStringPtr(d.Get("description"))
		hasChanged = true
	}

	if d.HasChange("tags") {
		req.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
		hasChanged = true
	}

	if d.HasChange("protected") {
		req.Protected = types.ExpandBoolPtr(d.Get("protected").(bool))
		hasChanged = true
	}

	if hasChanged {
		_, err = api.UpdateServer(req, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("commitment_period") {
		_, err := api.UpgradeServerCommitment(&baremetal.UpgradeServerCommitmentRequest{
			Zone:     zone,
			ServerID: server.ID,
			Period:   baremetal.CommitmentPeriod(d.Get("commitment_period").(string)),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("auto_renewable_commitment") {
		if !hasActiveCommitment(server) {
			return diag.Diagnostics{
				{
					Severity:      diag.Error,
					Summary:       "Cannot update `auto_renewable_commitment` on an uncommitted server",
					Detail:        "This server is billed hourly or its commitment period has already ended.",
					AttributePath: cty.GetAttrPath("auto_renewable_commitment"),
				},
			}
		}

		_, err = api.UpdateServerCommitment(&baremetal.UpdateServerCommitmentRequest{
			ServerID:    zonedID.ID,
			AutoRenewal: d.Get("auto_renewable_commitment").(bool),
		}, scw.WithContext(ctx))
		if err != nil && !httperrors.Is404(err) {
			return diag.FromErr(err)
		}
	}

	var password string
	if _, ok := d.GetOk("password_wo_version"); ok {
		password = d.GetRawConfig().GetAttr("password_wo").AsString()
	} else {
		password = d.Get("password").(string)
	}

	var servicePassword string
	if _, ok := d.GetOk("service_password_wo_version"); ok {
		servicePassword = d.GetRawConfig().GetAttr("service_password_wo").AsString()
	} else {
		servicePassword = d.Get("service_password").(string)
	}

	installReq := &baremetal.InstallServerRequest{
		Zone:            zonedID.Zone,
		ServerID:        zonedID.ID,
		Hostname:        types.ExpandStringWithDefault(d.Get("hostname"), d.Get("name").(string)),
		SSHKeyIDs:       types.ExpandStrings(d.Get("ssh_key_ids")),
		User:            types.ExpandStringPtr(d.Get("user")),
		Password:        types.ExpandStringPtr(password),
		ServiceUser:     types.ExpandStringPtr(d.Get("service_user")),
		ServicePassword: types.ExpandStringPtr(servicePassword),
	}

	if file, ok := d.GetOk("partitioning"); ok && file.(string) != "" {
		partitioningSchema := baremetal.Schema{}
		todecode, _ := file.(string)

		err = json.Unmarshal([]byte(todecode), &partitioningSchema, json.RejectUnknownMembers(true))
		if err != nil {
			return diag.FromErr(err)
		}

		installReq.PartitioningSchema = &partitioningSchema
	}

	if d.HasChange("os") {
		if diags := validateInstallConfig(ctx, d, m); len(diags) > 0 {
			return diags
		}

		err = installServer(ctx, d, api, installReq)
		if err != nil {
			return diag.FromErr(err)
		}

		_, err = waitForServerInstall(ctx, api, zonedID.Zone, zonedID.ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	var diags diag.Diagnostics

	if d.HasChanges("ssh_key_ids", "user", "password", "password_wo_version", "service_password", "service_password_wo_version", "partitioning", "reinstall_on_config_changes") {
		if !d.Get("reinstall_on_config_changes").(bool) && !d.HasChange("os") {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Changes have been made on your config",
				Detail: "[WARN] This change induce the reinstall of your server. " +
					"If this behaviour is wanted, please set 'reinstall_on_config_changes' argument to true",
			})
		} else {
			if diags := validateInstallConfig(ctx, d, m); len(diags) > 0 {
				return diags
			}

			err = installServer(ctx, d, api, installReq)
			if err != nil {
				return diag.FromErr(err)
			}

			_, err = waitForServerInstall(ctx, api, zonedID.Zone, zonedID.ID, d.Timeout(schema.TimeoutUpdate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	return append(diags, ResourceServerRead(ctx, d, m)...)
}

func ResourceServerDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zonedID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	server, err := api.GetServer(&baremetal.GetServerRequest{
		Zone:     zonedID.Zone,
		ServerID: zonedID.ID,
	})
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	if server.Protected {
		return diag.Diagnostics{
			{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("Cannot delete protected baremetal server %q", server.Name),
				Detail: "This server has `protected = true`, so its deletion is denied by the Scaleway API. " +
					"To delete it, set `protected = false` in your configuration and run `terraform apply` " +
					"to unprotect the server, then run `terraform destroy`.",
				AttributePath: cty.GetAttrPath("protected"),
			},
		}
	}

	if hasActiveCommitment(server) {
		if server.Commitment.AutoRenewal {
			server, err = api.DeleteServer(&baremetal.DeleteServerRequest{
				Zone:     zonedID.Zone,
				ServerID: zonedID.ID,
			}, scw.WithContext(ctx))
			if err != nil && !httperrors.Is404(err) {
				return diag.FromErr(err)
			}
		}

		_ = d.Set("auto_renewable_commitment", server.Commitment.AutoRenewal)
		_ = d.Set("termination_scheduled", server.ScheduledDeletion)
		_ = d.Set("commitment_end_date", types.FlattenTime(server.Commitment.EndAt))

		return diag.Diagnostics{
			{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("Baremetal server %q is committed until %s — termination scheduled", server.Name, server.Commitment.EndAt.Format(time.RFC3339)),
				Detail: "Termination has been scheduled on the Scaleway API for your server. " +
					"Attached resources were not detached so the server remains usable until that date. " +
					"To remove attached resources (such as a VPC or private network) earlier, remove them from your " +
					"Terraform configuration and run `terraform apply`.",
				AttributePath: cty.GetAttrPath("commitment_end_date"),
			},
		}
	}

	err = detachAllPrivateNetworkFromServer(ctx, d, m, zonedID.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = api.DeleteServer(&baremetal.DeleteServerRequest{
		Zone:     zonedID.Zone,
		ServerID: zonedID.ID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = waitForServer(ctx, api, zonedID.Zone, zonedID.ID, d.Timeout(schema.TimeoutDelete))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}

func installAttributeMissing(field *baremetal.OSOSField, d *schema.ResourceData, attribute string) bool {
	if field != nil && field.Required && field.DefaultValue == nil {
		var attributeExists bool

		switch attribute {
		case "password", "service_password":
			// Handle write only attributes based on their wo_version
			if _, ok := d.GetOk(attribute + "_wo_version"); ok {
				passwordWO := d.GetRawConfig().GetAttr(attribute + "_wo").AsString()
				attributeExists = passwordWO != ""
			} else {
				_, attributeExists = d.GetOk(attribute)
			}
		default:
			_, attributeExists = d.GetOk(attribute)
		}

		if !attributeExists {
			return true
		}
	}

	return false
}

// validateInstallConfig validates that schema contains attribute required for OS install
func validateInstallConfig(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	baremetalAPI, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	os, err := baremetalAPI.GetOS(&baremetal.GetOSRequest{
		Zone: zone,
		OsID: locality.ExpandID(d.Get("os")),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	diags := diag.Diagnostics(nil)

	installAttributes := []struct {
		Field     *baremetal.OSOSField
		Attribute string
	}{
		{
			Attribute: "user",
			Field:     os.User,
		},
		{
			Attribute: "password",
			Field:     os.Password,
		},
		{
			Attribute: "service_user",
			Field:     os.ServiceUser,
		},
		{
			Attribute: "service_password",
			Field:     os.ServicePassword,
		},
	}
	for _, installAttr := range installAttributes {
		if installAttributeMissing(installAttr.Field, d, installAttr.Attribute) {
			diags = append(diags, diag.Diagnostic{
				Severity:      diag.Error,
				Summary:       installAttr.Attribute + " attribute is required",
				Detail:        installAttr.Attribute + " is required for this os",
				AttributePath: cty.GetAttrPath(installAttr.Attribute),
			})
		}
	}

	return diags
}
