package lb

import (
	"context"
	_ "embed"
	"net"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	lbSDK "github.com/scaleway/scaleway-sdk-go/api/lb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
)

//go:embed descriptions/lb_ip_resource.md
var ipResourceDescription string

const flexibleIPDeprecationMessage = "Load Balancer flexible IPs are deprecated, please use a `scaleway_ipam_ip` " +
	"attached through the `ipam_ip_ids` argument of `scaleway_lb` instead"

func ResourceIP() *schema.Resource {
	return &schema.Resource{
		Description:        ipResourceDescription,
		DeprecationMessage: flexibleIPDeprecationMessage,
		CreateContext:      resourceLbIPCreate,
		ReadContext:        resourceLbIPRead,
		UpdateContext:      resourceLbIPUpdate,
		DeleteContext:      resourceLbIPDelete,
		Identity:           identity.DefaultZonal(),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Read:    schema.DefaultTimeout(defaultLbLbTimeout),
			Update:  schema.DefaultTimeout(defaultLbLbTimeout),
			Delete:  schema.DefaultTimeout(defaultLbLbTimeout),
			Default: schema.DefaultTimeout(defaultLbLbTimeout),
		},
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{Version: 0, Type: lbUpgradeV1SchemaType(), Upgrade: UpgradeStateV1Func},
		},
		SchemaFunc: ipSchema,
	}
}

func ipSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"reverse": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "The reverse domain name for this IP",
		},
		"zone": zonal.Schema(),
		// Computed
		"organization_id": account.OrganizationIDSchema(),
		"project_id":      account.ProjectIDSchema(),
		"ip_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The load-balancer public IP address",
		},
		"lb_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The ID of the load balancer attached to this IP, if any",
		},
		"is_ipv6": {
			Type:        schema.TypeBool,
			Optional:    true,
			ForceNew:    true,
			Default:     false,
			Description: "If true, creates a Flexible IP with an IPv6 address",
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "The tags associated with the flexible IP",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the IP",
		},
		"region": regional.ComputedSchema(),
	}
}

func resourceLbIPCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	lbAPI, zone, err := lbAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zoneAttribute, ok := d.GetOk("zone")
	if ok {
		zone = scw.Zone(zoneAttribute.(string))
	}

	createReq := &lbSDK.ZonedAPICreateIPRequest{
		Zone:      zone,
		ProjectID: types.ExpandStringPtr(d.Get("project_id")),
		IsIPv6:    d.Get("is_ipv6").(bool),
		Tags:      types.ExpandStrings(d.Get("tags")),
	}

	res, err := lbAPI.CreateIP(createReq, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	err = identity.SetZonalIdentity(d, res.Zone, res.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	// The reverse is set after creation so it can be retried until it resolves to the newly allocated IP.
	if reverse, ok := d.GetOk("reverse"); ok {
		err = retryUpdateIPReverseDNS(ctx, lbAPI, &lbSDK.ZonedAPIUpdateIPRequest{
			Zone:    res.Zone,
			IPID:    res.ID,
			Reverse: types.ExpandStringPtr(reverse),
		}, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return resourceLbIPRead(ctx, d, m)
}

func resourceLbIPRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	lbAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	ip, err := lbAPI.GetIP(&lbSDK.ZonedAPIGetIPRequest{
		Zone: zone,
		IPID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	// check lb state if it is attached
	if ip.LBID != nil {
		_, err = waitForLB(ctx, lbAPI, zone, *ip.LBID, d.Timeout(schema.TimeoutRead))
		if err != nil {
			if httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	}

	diags := setIPState(d, ip, zone)

	err = identity.SetZonalIdentity(d, ip.Zone, ip.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func setIPState(d *schema.ResourceData, ip *lbSDK.IP, zone scw.Zone) diag.Diagnostics {
	region, _ := zone.Region()
	_ = d.Set("region", string(region))
	_ = d.Set("zone", ip.Zone.String())
	_ = d.Set("organization_id", ip.OrganizationID)
	_ = d.Set("project_id", ip.ProjectID)
	_ = d.Set("ip_address", ip.IPAddress)
	_ = d.Set("reverse", ip.Reverse)
	_ = d.Set("lb_id", types.FlattenStringPtr(ip.LBID))
	_ = d.Set("tags", ip.Tags)
	_ = d.Set("srn", ip.Srn)

	isIPv6 := false

	if ip.IPAddress != "" {
		parsedIP := net.ParseIP(ip.IPAddress)
		if parsedIP != nil && parsedIP.To4() == nil {
			isIPv6 = true
		}
	}

	_ = d.Set("is_ipv6", isIPv6)

	return nil
}

func resourceLbIPUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	lbAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	var ip *lbSDK.IP

	err = retry.RetryContext(ctx, d.Timeout(schema.TimeoutUpdate), func() *retry.RetryError {
		res, errGet := lbAPI.GetIP(&lbSDK.ZonedAPIGetIPRequest{
			Zone: zone,
			IPID: ID,
		}, scw.WithContext(ctx))
		if err != nil {
			if httperrors.Is403(errGet) {
				return retry.RetryableError(errGet)
			}

			return retry.NonRetryableError(errGet)
		}

		ip = res

		return nil
	})
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	if ip.LBID != nil {
		_, err = waitForLB(ctx, lbAPI, zone, *ip.LBID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			if httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	}

	updateRequest := &lbSDK.ZonedAPIUpdateIPRequest{
		Zone: zone,
		IPID: ID,
	}

	hasChanged := false

	if d.HasChange("reverse") {
		updateRequest.Reverse = types.ExpandStringPtr(d.Get("reverse"))
		hasChanged = true
	}

	if d.HasChange("tags") {
		updateRequest.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
		hasChanged = true
	}

	if hasChanged {
		if updateRequest.Reverse != nil {
			err = retryUpdateIPReverseDNS(ctx, lbAPI, updateRequest, d.Timeout(schema.TimeoutUpdate))
		} else {
			_, err = lbAPI.UpdateIP(updateRequest, scw.WithContext(ctx))
		}

		if err != nil {
			return diag.FromErr(err)
		}
	}

	if ip.LBID != nil {
		_, err = waitForLB(ctx, lbAPI, zone, *ip.LBID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			if httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	}

	return resourceLbIPRead(ctx, d, m)
}

//gocyclo:ignore
func resourceLbIPDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	lbAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	var ip *lbSDK.IP

	err = retry.RetryContext(ctx, d.Timeout(schema.TimeoutDelete), func() *retry.RetryError {
		res, errGet := lbAPI.GetIP(&lbSDK.ZonedAPIGetIPRequest{
			Zone: zone,
			IPID: ID,
		}, scw.WithContext(ctx))
		if err != nil {
			if httperrors.Is403(errGet) {
				return retry.RetryableError(errGet)
			}

			return retry.NonRetryableError(errGet)
		}

		ip = res

		return nil
	})
	if err != nil {
		return diag.FromErr(err)
	}

	// check lb state
	if ip != nil && ip.LBID != nil {
		_, err = waitForLB(ctx, lbAPI, zone, *ip.LBID, d.Timeout(schema.TimeoutDelete))
		if err != nil {
			if httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	}

	err = lbAPI.ReleaseIP(&lbSDK.ZonedAPIReleaseIPRequest{
		Zone: zone,
		IPID: ID,
	}, scw.WithContext(ctx))

	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	// check lb state
	if ip != nil && ip.LBID != nil {
		_, err = waitForLB(ctx, lbAPI, zone, *ip.LBID, d.Timeout(schema.TimeoutDelete))
		if err != nil {
			if httperrors.Is404(err) || httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	}

	return nil
}
