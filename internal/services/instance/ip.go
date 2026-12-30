package instance

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	instanceSDK "github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/instance_ip_resource.md
var ipResourceDescription string

func ResourceIP() *schema.Resource {
	return &schema.Resource{
		Description:   ipResourceDescription,
		CreateContext: ResourceInstanceIPCreate,
		ReadContext:   ResourceInstanceIPRead,
		UpdateContext: ResourceInstanceIPUpdate,
		DeleteContext: ResourceInstanceIPDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Default: schema.DefaultTimeout(defaultInstanceIPTimeout),
		},
		SchemaVersion: 0,
		SchemaFunc:    ipSchema,
		Identity:      identity.DefaultZonal(),
	}
}

func ipSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The IP address",
		},
		"prefix": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The IP prefix",
		},
		"type": {
			Type:             schema.TypeString,
			Computed:         true,
			Optional:         true,
			ForceNew:         true,
			Description:      "The type of instance IP",
			ValidateDiagFunc: verify.ValidateEnum[instanceSDK.IPType](),
		},
		"reverse": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The reverse DNS for this IP",
		},
		"server_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The server associated with this IP",
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "The tags associated with the ip",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the IP",
		},
		"zone":            zonal.Schema(),
		"organization_id": account.OrganizationIDSchema(),
		"project_id":      account.ProjectIDSchema(),
	}
}

func ResourceInstanceIPCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	req := &instanceSDK.CreateIPRequest{
		Zone:    zone,
		Project: types.ExpandStringPtr(d.Get("project_id")),
		Type:    instanceSDK.IPType(d.Get("type").(string)),
	}
	tags := types.ExpandStrings(d.Get("tags"))

	if len(tags) > 0 {
		req.Tags = tags
	}

	res, err := instanceAPI.CreateIP(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	reverseRaw, ok := d.GetOk("reverse")
	if ok {
		if reverseStrPtr := types.ExpandStringPtr(reverseRaw); reverseStrPtr != nil {
			req := &instanceSDK.UpdateIPRequest{
				IP:      res.IP.ID,
				Reverse: &instanceSDK.NullableStringValue{Value: *reverseStrPtr},
				Zone:    zone,
			}

			_, err = instanceAPI.UpdateIP(req, scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	err = identity.SetZonalIdentity(d, res.IP.Zone, res.IP.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return setIPState(d, res.IP, m)
}

func ResourceInstanceIPUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	req := &instanceSDK.UpdateIPRequest{
		IP:   ID,
		Zone: zone,
	}

	if d.HasChange("tags") {
		req.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
	}

	_, err = instanceAPI.UpdateIP(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceInstanceIPRead(ctx, d, m)
}

func setIPState(d *schema.ResourceData, ip *instanceSDK.IP, m any) diag.Diagnostics {
	address := ip.Address.String()

	prefix := ip.Prefix.String()
	if prefix == types.NetIPNil {
		ipnet := scw.IPNet{}
		_ = (&ipnet).UnmarshalJSON([]byte("\"" + ip.Address.String() + "\""))
		prefix = ipnet.String()
	}

	if address == types.NetIPNil {
		address = ip.Prefix.IP.String()
	}

	_ = d.Set("address", address)
	_ = d.Set("prefix", prefix)
	_ = d.Set("zone", ip.Zone)
	_ = d.Set("organization_id", ip.Organization)
	_ = d.Set("project_id", ip.Project)
	_ = d.Set("reverse", ip.Reverse)
	_ = d.Set("type", ip.Type)

	if len(ip.Tags) > 0 {
		_ = d.Set("tags", types.FlattenSliceString(ip.Tags))
	}

	if ip.Server != nil {
		_ = d.Set("server_id", zonal.NewIDString(ip.Zone, ip.Server.ID))
	} else {
		_ = d.Set("server_id", "")
	}

	// instance/v1 does not return srn.
	// IPs are present in both instance/v1 and IPAM with the same id, but will no longer be GETable
	// in instance/v2alpha1 (they will only remain in the IPAM scope). This is why their SRN, as
	// currently returned by IPAM API, is an IPAM SRN.
	srn, err := BuildSRN(meta.ExtractScwClient(m), "ipam", "ips", ip.Zone, ip.ID, "")
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("srn", srn)

	return nil
}

func ResourceInstanceIPRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	res, err := instanceAPI.GetIP(&instanceSDK.GetIPRequest{
		IP:   ID,
		Zone: zone,
	}, scw.WithContext(ctx))
	if err != nil {
		// We check for 403 because instance API returns 403 for a deleted IP
		if httperrors.Is404(err) || httperrors.Is403(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	err = identity.SetZonalIdentity(d, res.IP.Zone, res.IP.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return setIPState(d, res.IP, m)
}

func ResourceInstanceIPDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIWithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	err = instanceAPI.DeleteIP(&instanceSDK.DeleteIPRequest{
		IP:   ID,
		Zone: zone,
	}, scw.WithContext(ctx))
	if err != nil {
		// We check for 403 because instance API returns 403 for a deleted IP
		if httperrors.Is404(err) || httperrors.Is403(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	return nil
}
