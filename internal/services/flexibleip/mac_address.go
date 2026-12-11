package flexibleip

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	flexibleip "github.com/scaleway/scaleway-sdk-go/api/flexibleip/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/cdf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/flexible_ip_mac_address_resource.md
var macaddressResourceDescription string

func ResourceMACAddress() *schema.Resource {
	return &schema.Resource{
		Description:   macaddressResourceDescription,
		CreateContext: ResourceFlexibleIPMACCreate,
		ReadContext:   ResourceFlexibleIPMACRead,
		UpdateContext: ResourceFlexibleIPMACUpdate,
		DeleteContext: ResourceFlexibleIPMACDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Identity: identity.DefaultZonal(),
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultFlexibleIPTimeout),
			Read:    schema.DefaultTimeout(defaultFlexibleIPTimeout),
			Update:  schema.DefaultTimeout(defaultFlexibleIPTimeout),
			Delete:  schema.DefaultTimeout(defaultFlexibleIPTimeout),
			Default: schema.DefaultTimeout(defaultFlexibleIPTimeout),
		},
		SchemaVersion: 0,
		SchemaFunc:    macAddressSchema,
		CustomizeDiff: cdf.LocalityCheck("flexible_ip_id"),
	}
}

func macAddressSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"flexible_ip_id": {
			Type:             schema.TypeString,
			Required:         true,
			ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
			Description:      "The ID of the flexible IP for which to generate a virtual MAC",
		},
		"type": {
			Type:             schema.TypeString,
			Required:         true,
			Description:      "The type of the virtual MAC",
			ValidateDiagFunc: verify.ValidateEnum[flexibleip.MACAddressType](),
		},
		"flexible_ip_ids_to_duplicate": {
			Type: schema.TypeSet,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional: true,
			Description: `The IDs of the flexible IPs on which to duplicate the virtual MAC

**NOTE** : The flexible IPs need to be attached to the same server for the operation to work.`,
		},
		// computed
		"address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Virtual MAC address",
		},
		"status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Virtual MAC status",
		},
		"created_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the creation of the virtual MAC (Format ISO 8601)",
		},
		"updated_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the last update of the virtual MAC (Format ISO 8601)",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the flexible IP",
		},
		"zone": zonal.Schema(),
	}
}

func ResourceFlexibleIPMACCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	fipAPI, zone, err := fipAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	fipID := locality.ExpandID(d.Get("flexible_ip_id"))

	_, err = waitFlexibleIP(ctx, fipAPI, zone, fipID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	res, err := fipAPI.GenerateMACAddr(&flexibleip.GenerateMACAddrRequest{
		Zone:    zone,
		FipID:   fipID,
		MacType: flexibleip.MACAddressType(d.Get("type").(string)),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	if res.MacAddress != nil {
		err = identity.SetZonalIdentity(d, res.MacAddress.Zone, res.MacAddress.ID)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	fip, err := waitFlexibleIP(ctx, fipAPI, zone, res.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	duplicateIDs, duplicateIDsExist := d.GetOk("flexible_ip_ids_to_duplicate")
	if duplicateIDsExist {
		dupIDs := types.ExpandStrings(duplicateIDs.(*schema.Set).List())
		for _, dupID := range dupIDs {
			_, err := fipAPI.DuplicateMACAddr(&flexibleip.DuplicateMACAddrRequest{
				Zone:               zone,
				FipID:              locality.ExpandID(dupID),
				DuplicateFromFipID: fip.ID,
			}, scw.WithContext(ctx))
			if err != nil {
				return diag.FromErr(err)
			}

			_, err = waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(dupID), d.Timeout(schema.TimeoutCreate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	return ResourceFlexibleIPMACRead(ctx, d, m)
}

func ResourceFlexibleIPMACRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	fipAPI, zone, err := fipAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	fipIDRaw := d.Get("flexible_ip_id")

	var fip *flexibleip.FlexibleIP

	if fipIDRaw != nil && fipIDRaw.(string) != "" {
		fip, err = fipAPI.GetFlexibleIP(&flexibleip.GetFlexibleIPRequest{
			Zone:  zone,
			FipID: locality.ExpandID(fipIDRaw),
		}, scw.WithContext(ctx))
		if err != nil {
			// We check for 403 because flexible API returns 403 for a deleted IP
			if httperrors.Is404(err) || httperrors.Is403(err) {
				d.SetId("")

				return nil
			}

			return diag.FromErr(err)
		}
	} else {
		zone, macID, err := zonal.ParseID(d.Id())
		if err != nil {
			return diag.FromErr(err)
		}

		fip, err = findFlexibleIPByMACID(ctx, fipAPI, zone, macID)
		if err != nil {
			return diag.FromErr(err)
		}

		if fip == nil {
			d.SetId("")

			return nil
		}
	}

	_ = d.Set("flexible_ip_id", zonal.NewIDString(zone, fip.ID))
	_ = d.Set("srn", fip.Srn)

	if fip.MacAddress != nil {
		_ = d.Set("type", fip.MacAddress.MacType.String())
		_ = d.Set("address", fip.MacAddress.MacAddress)
		_ = d.Set("status", fip.MacAddress.Status.String())
		_ = d.Set("created_at", types.FlattenTime(fip.MacAddress.CreatedAt))
		_ = d.Set("updated_at", types.FlattenTime(fip.MacAddress.UpdatedAt))
		_ = d.Set("zone", fip.MacAddress.Zone)

		err = identity.SetZonalIdentity(d, fip.MacAddress.Zone, fip.MacAddress.ID)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	_ = d.Set("flexible_ip_ids_to_duplicate", types.ExpandStrings(d.Get("flexible_ip_ids_to_duplicate").(*schema.Set).List()))

	return nil
}

func ResourceFlexibleIPMACUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	fipAPI, zone, err := fipAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	flexibleIP, err := waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(d.Get("flexible_ip_id")), d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	if d.HasChange("flexible_ip_id") {
		oldFipInterface, newFipInterface := d.GetChange("flexible_ip_id")
		oldFipID := locality.ExpandID(oldFipInterface.(string))
		newFipID := locality.ExpandID(newFipInterface.(string))

		res, err := fipAPI.MoveMACAddr(&flexibleip.MoveMACAddrRequest{
			Zone:     zone,
			FipID:    oldFipID,
			DstFipID: newFipID,
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		flexibleIP, err = waitFlexibleIP(ctx, fipAPI, zone, res.ID, d.Timeout(schema.TimeoutUpdate))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	if d.HasChange("flexible_ip_ids_to_duplicate") {
		oldID, newID := d.GetChange("flexible_ip_ids_to_duplicate")
		oldIDs := types.ExpandStrings(oldID.(*schema.Set).List())
		newIDs := types.ExpandStrings(newID.(*schema.Set).List())

		// Handle added flexible IPs
		for _, newID := range newIDs {
			if !types.SliceContainsString(oldIDs, newID) {
				_, err = waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(newID), d.Timeout(schema.TimeoutUpdate))
				if err != nil {
					return diag.FromErr(err)
				}

				_, err := fipAPI.DuplicateMACAddr(&flexibleip.DuplicateMACAddrRequest{
					Zone:               zone,
					FipID:              locality.ExpandID(newID),
					DuplicateFromFipID: flexibleIP.ID,
				}, scw.WithContext(ctx))
				if err != nil {
					return diag.FromErr(err)
				}

				_, err = waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(newID), d.Timeout(schema.TimeoutUpdate))
				if err != nil {
					return diag.FromErr(err)
				}
			}
		}
		// Handle removed flexible IPs
		for _, oldID := range oldIDs {
			if !types.SliceContainsString(newIDs, oldID) {
				err = fipAPI.DeleteMACAddr(&flexibleip.DeleteMACAddrRequest{
					Zone:  zone,
					FipID: locality.ExpandID(oldID),
				}, scw.WithContext(ctx))
				if err != nil {
					return diag.FromErr(err)
				}

				_, err = waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(oldID), d.Timeout(schema.TimeoutUpdate))
				if err != nil {
					return diag.FromErr(err)
				}
			}
		}
	}

	_, err = waitFlexibleIP(ctx, fipAPI, zone, flexibleIP.ID, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceFlexibleIPMACRead(ctx, d, m)
}

func ResourceFlexibleIPMACDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	fipAPI, zone, err := fipAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	flexibleIP, err := waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(d.Get("flexible_ip_id")), d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	err = fipAPI.DeleteMACAddr(&flexibleip.DeleteMACAddrRequest{
		FipID: flexibleIP.MacAddress.ID,
		Zone:  zone,
	}, scw.WithContext(ctx))
	if err != nil && !httperrors.Is404(err) && !httperrors.Is403(err) {
		return diag.FromErr(err)
	}

	_, err = waitFlexibleIP(ctx, fipAPI, zone, locality.ExpandID(d.Get("flexible_ip_id")), d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}
