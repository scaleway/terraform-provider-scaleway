package vpc

import (
	"context"
	_ "embed"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/scaleway/scaleway-sdk-go/api/vpc/v2"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/vpc_private_network_resource.md
var privateNetworkResourceDescription string

func ResourcePrivateNetwork() *schema.Resource {
	return &schema.Resource{
		Description:   privateNetworkResourceDescription,
		CreateContext: ResourceVPCPrivateNetworkCreate,
		ReadContext:   ResourceVPCPrivateNetworkRead,
		UpdateContext: ResourceVPCPrivateNetworkUpdate,
		DeleteContext: ResourceVPCPrivateNetworkDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{Version: 0, Type: vpcPrivateNetworkUpgradeV1SchemaType(), Upgrade: vpcPrivateNetworkV1SUpgradeFunc},
		},
		SchemaFunc: privateNetworkSchema,
		Identity:   identity.DefaultRegional(),
	}
}

func privateNetworkSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The name of the private network",
			Computed:    true,
		},
		"ipv4_subnet": {
			Type:        schema.TypeList,
			Optional:    true,
			Description: "The IPv4 subnet associated with the private network",
			Computed:    true,
			MaxItems:    1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"subnet": {
						Type:         schema.TypeString,
						Optional:     true,
						Computed:     true,
						ForceNew:     true,
						Description:  "The subnet CIDR",
						ValidateFunc: validation.IsCIDRNetwork(0, 32),
					},
					// computed
					"id": {
						Type:        schema.TypeString,
						Description: "The subnet ID",
						Computed:    true,
					},
					"created_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the creation of the subnet",
					},
					"updated_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the last update of the subnet",
					},
					"address": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The network address of the subnet in dotted decimal notation, e.g., '192.168.0.0' for a '192.168.0.0/24' subnet",
					},
					"subnet_mask": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The subnet mask expressed in dotted decimal notation, e.g., '255.255.255.0' for a /24 subnet",
					},
					"prefix_length": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "The length of the network prefix, e.g., 24 for a 255.255.255.0 mask",
					},
					"srn": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The Scaleway Resource Name (SRN) of the subnet",
					},
				},
			},
		},
		"ipv6_subnets": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "The IPv6 subnet associated with the private network",
			Computed:    true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"subnet": {
						Type:         schema.TypeString,
						Optional:     true,
						Computed:     true,
						ForceNew:     true,
						Description:  "The subnet CIDR",
						ValidateFunc: validation.IsCIDRNetwork(0, 128),
					},
					// computed
					"id": {
						Type:        schema.TypeString,
						Description: "The subnet ID",
						Computed:    true,
					},
					"created_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the creation of the subnet",
					},
					"updated_at": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The date and time of the last update of the subnet",
					},
					"address": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The network address of the subnet in dotted decimal notation, e.g., '192.168.0.0' for a '192.168.0.0/24' subnet",
					},
					"subnet_mask": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The subnet mask expressed in dotted decimal notation, e.g., '255.255.255.0' for a /24 subnet",
						Deprecated:  "Get subnet size by using field prefix_length",
					},
					"prefix_length": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "The length of the network prefix, e.g., 24 for a 255.255.255.0 mask",
					},
					"srn": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The Scaleway Resource Name (SRN) of the subnet",
					},
				},
			},
		},
		"tags": {
			Type:        schema.TypeList,
			Optional:    true,
			Description: "The tags associated with private network",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
		"is_regional": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Deprecated:  "This field is deprecated and will be removed in the next major version",
			Description: "Defines whether the private network is Regional. By default, it will be Zonal",
		},
		"vpc_id": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			ForceNew:    true,
			Description: "The VPC in which to create the private network",
		},
		"enable_default_route_propagation": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "Defines whether default v4 and v6 routes are propagated for this Private Network",
		},
		"project_id": account.ProjectIDSchema(),
		"zone": {
			Type:             schema.TypeString,
			Description:      "The zone you want to attach the resource to",
			Optional:         true,
			Computed:         true,
			Deprecated:       "This field is deprecated and will be removed in the next major version, please use `region` instead",
			ValidateDiagFunc: verify.ValidateStringInSliceWithWarning(zonal.AllZones(), "zone"),
		},
		"region": regional.Schema(),
		// Computed elements
		"organization_id": account.OrganizationIDSchema(),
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
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the private network",
		},
	}
}

func ResourceVPCPrivateNetworkCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	vpcAPI, region, err := vpcAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	ipv4Subnets, ipv6Subnets, err := expandSubnets(d)
	if err != nil {
		return diag.FromErr(err)
	}

	req := &vpc.CreatePrivateNetworkRequest{
		Name:                           types.ExpandOrGenerateString(d.Get("name"), "pn"),
		Tags:                           types.ExpandStrings(d.Get("tags")),
		DefaultRoutePropagationEnabled: d.Get("enable_default_route_propagation").(bool),
		ProjectID:                      d.Get("project_id").(string),
		Region:                         region,
	}

	if _, ok := d.GetOk("vpc_id"); ok {
		vpcID := regional.ExpandID(d.Get("vpc_id").(string)).ID
		req.VpcID = types.ExpandUpdatedStringPtr(vpcID)
	}

	if ipv4Subnets != nil {
		req.Subnets = append(req.Subnets, ipv4Subnets...)
	}

	if ipv6Subnets != nil {
		req.Subnets = append(req.Subnets, ipv6Subnets...)
	}

	pn, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*vpc.PrivateNetwork, error) {
		return vpcAPI.CreatePrivateNetwork(req, scw.WithContext(ctx))
	})
	if err != nil {
		return diag.FromErr(err)
	}

	err = identity.SetRegionalIdentity(d, region, pn.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceVPCPrivateNetworkRead(ctx, d, m)
}

func ResourceVPCPrivateNetworkRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	vpcAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	pn, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*vpc.PrivateNetwork, error) {
		return vpcAPI.GetPrivateNetwork(&vpc.GetPrivateNetworkRequest{
			PrivateNetworkID: ID,
			Region:           region,
		}, scw.WithContext(ctx))
	})
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	diags := setPrivateNetworkState(d, m, pn)

	err = identity.SetRegionalIdentity(d, region, ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func setPrivateNetworkState(d *schema.ResourceData, m any, pn *vpc.PrivateNetwork) diag.Diagnostics {
	zone, err := meta.ExtractZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("name", pn.Name)
	_ = d.Set("vpc_id", regional.NewIDString(pn.Region, pn.VpcID))
	_ = d.Set("organization_id", pn.OrganizationID)
	_ = d.Set("project_id", pn.ProjectID)
	_ = d.Set("created_at", types.FlattenTime(pn.CreatedAt))
	_ = d.Set("updated_at", types.FlattenTime(pn.UpdatedAt))
	_ = d.Set("tags", pn.Tags)
	_ = d.Set("enable_default_route_propagation", pn.DefaultRoutePropagationEnabled)
	_ = d.Set("region", pn.Region.String())
	_ = d.Set("is_regional", true)
	_ = d.Set("zone", zone)
	_ = d.Set("srn", pn.Srn)

	ipv4Subnet, ipv6Subnets := FlattenAndSortSubnets(pn.Subnets)
	_ = d.Set("ipv4_subnet", ipv4Subnet)
	_ = d.Set("ipv6_subnets", ipv6Subnets)

	return nil
}

func ResourceVPCPrivateNetworkUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	vpcAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	err = transport.RetryOnStatus(ctx, transport.IAMPropagation, func(ctx context.Context) error {
		_, err := vpcAPI.UpdatePrivateNetwork(&vpc.UpdatePrivateNetworkRequest{
			PrivateNetworkID:               ID,
			Region:                         region,
			Name:                           new(d.Get("name").(string)),
			Tags:                           types.ExpandUpdatedStringsPtr(d.Get("tags")),
			DefaultRoutePropagationEnabled: types.ExpandBoolPtr(d.Get("enable_default_route_propagation").(bool)),
		}, scw.WithContext(ctx))

		return err
	})
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceVPCPrivateNetworkRead(ctx, d, m)
}

func ResourceVPCPrivateNetworkDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	vpcAPI, region, ID, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	err = retry.RetryContext(ctx, 2*time.Minute, func() *retry.RetryError {
		err := transport.RetryOnStatus(ctx, transport.IAMPropagation, func(ctx context.Context) error {
			return vpcAPI.DeletePrivateNetwork(&vpc.DeletePrivateNetworkRequest{
				PrivateNetworkID: ID,
				Region:           region,
			}, scw.WithContext(ctx))
		})
		if err != nil {
			if httperrors.Is412(err) {
				return retry.RetryableError(err)
			} else if !httperrors.Is404(err) {
				return retry.NonRetryableError(err)
			}
		}

		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}
