package instance

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	instance "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	ipamAPI "github.com/scaleway/scaleway-sdk-go/api/ipam/v1"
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
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
)

//go:embed descriptions/instance_private_nic_resource.md
var privateNICResourceDescription string

func privateNICIdentity() *schema.ResourceIdentity {
	return identity.WrapSchemaMap(map[string]*schema.Schema{
		"zone":           identity.DefaultZoneAttribute(),
		"server_id":      {Type: schema.TypeString, Description: "The ID of the server", RequiredForImport: true},
		"private_nic_id": {Type: schema.TypeString, Description: "The ID of the Private NIC", RequiredForImport: true},
	})
}

func ResourcePrivateNIC() *schema.Resource {
	return &schema.Resource{
		Description:   privateNICResourceDescription,
		CreateContext: ResourceInstancePrivateNICCreate,
		ReadContext:   ResourceInstancePrivateNICRead,
		UpdateContext: ResourceInstancePrivateNICUpdate,
		DeleteContext: ResourceInstancePrivateNICDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultInstancePrivateNetworkInterfaceWaitTimeout),
			Read:    schema.DefaultTimeout(defaultInstancePrivateNetworkInterfaceWaitTimeout),
			Update:  schema.DefaultTimeout(defaultInstancePrivateNetworkInterfaceWaitTimeout),
			Delete:  schema.DefaultTimeout(defaultInstancePrivateNetworkInterfaceWaitTimeout),
			Default: schema.DefaultTimeout(defaultInstancePrivateNetworkInterfaceWaitTimeout),
		},
		SchemaFunc:    privateNicSchema,
		CustomizeDiff: cdf.LocalityCheck("server_id", "private_network_id"),
		Identity:      privateNICIdentity(),
	}
}

func privateNicSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"server_id": {
			Type:        schema.TypeString,
			Description: "The server ID",
			Optional:    true,
			ForceNew:    true,
		},
		"private_network_id": {
			Type:             schema.TypeString,
			Description:      "The private network ID",
			Required:         true,
			ForceNew:         true,
			DiffSuppressFunc: dsf.Locality,
		},
		"security_group_id": {
			Type:             schema.TypeString,
			Description:      "The ID of the security group associated with this interface",
			Optional:         true,
			DiffSuppressFunc: dsf.Locality,
		},
		"mac_address": {
			Type:        schema.TypeString,
			Description: "MAC address of the NIC",
			Computed:    true,
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "The tags associated with the private-nic",
		},
		"ip_ids": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "IPAM ip list, should be for internal use only",
			ForceNew:    true,
			Deprecated:  "Setting this attribute won't have any effect, please use ipam_ip_ids instead.",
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
		"ipam_ip_ids": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			ForceNew:    true,
			Description: "IPAM IDs of a pre-reserved IP addresses to assign to the Instance in the requested private network",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the private network interface",
		},
		"status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Current status of the private network interface",
		},
		"zone":       zonal.Schema(),
		"project_id": account.ProjectIDSchema(),
	}
}

func ResourceInstancePrivateNICCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPIV1, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	projectID := d.Get("project_id").(string)

	createPrivateNICRequest := &instance.CreatePrivateNetworkInterfaceRequest{
		Zone:             zone,
		PrivateNetworkID: regional.ExpandID(d.Get("private_network_id").(string)).ID,
		Tags:             types.ExpandStrings(d.Get("tags")),
		IPIDs:            locality.ExpandIDs(d.Get("ipam_ip_ids")),
		ProjectID:        projectID,
	}

	if serverID := d.Get("server_id").(string); serverID != "" {
		createPrivateNICRequest.ServerID = new(zonal.ExpandID(serverID).ID)

		server, err := waitForServer(ctx, instanceAPIV1, zone, locality.ExpandID(serverID), d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}

		if projectID == "" {
			createPrivateNICRequest.ProjectID = server.Project
		}
	}

	if sgID := d.Get("security_group_id").(string); sgID != "" {
		createPrivateNICRequest.SecurityGroupID = new(zonal.ExpandID(sgID).ID)
	}

	instanceAPI, zone, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	pni, err := instanceAPI.CreatePrivateNetworkInterface(
		createPrivateNICRequest,
		scw.WithContext(ctx),
	)
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForPrivateNetworkInterface(ctx, instanceAPI, zone, pni.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	err = identity.SetMultiPartIdentity(d, map[string]string{
		"zone":           zone.String(),
		"server_id":      pni.ServerID,
		"private_nic_id": pni.ID,
	}, "zone", "server_id", "private_nic_id")
	if err != nil {
		return diag.FromErr(err)
	}

	return setPrivateNICState(ctx, d, pni, m)
}

func setPrivateNICState(ctx context.Context, d *schema.ResourceData, pni *instance.PrivateNetworkInterface, m any) diag.Diagnostics {
	region, err := pni.Zone.Region()
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("zone", pni.Zone)
	_ = d.Set("private_network_id", regional.NewIDString(region, pni.PrivateNetworkID))
	_ = d.Set("mac_address", pni.MacAddress)
	_ = d.Set("project_id", pni.ProjectID)
	_ = d.Set("srn", pni.Srn)
	_ = d.Set("status", pni.Status)

	if len(pni.Tags) > 0 {
		_ = d.Set("tags", pni.Tags)
	}

	if pni.ServerID != "" {
		_ = d.Set("server_id", zonal.NewIDString(pni.Zone, pni.ServerID))
	} else {
		_ = d.Set("server_id", "")
	}

	if pni.SecurityGroupID != "" {
		_ = d.Set("security_group_id", zonal.NewIDString(pni.Zone, pni.SecurityGroupID))
	} else {
		_ = d.Set("security_group_id", "")
	}

	// Get private NIC's private IPs if possible
	opts := &ipam.GetResourcePrivateIPsOptions{
		ResourceID:       &pni.ID,
		ResourceType:     new(ipamAPI.ResourceTypeInstancePrivateNic),
		PrivateNetworkID: &pni.PrivateNetworkID,
		ProjectID:        &pni.ProjectID,
	}

	privateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, region, opts)

	switch {
	case err == nil:
		_ = d.Set("private_ips", privateIPs)
	case httperrors.Is403(err):
		return diag.Diagnostics{{
			Severity:      diag.Warning,
			Summary:       "Unauthorized to read private network interface's private IPs, please check your IAM permissions",
			Detail:        err.Error(),
			AttributePath: cty.GetAttrPath("private_ips"),
		}}
	default:
		return diag.Diagnostics{{
			Severity:      diag.Warning,
			Summary:       fmt.Sprintf("Unable to get private IPs for private network interface %s (server_id: %q)", pni.ID, pni.ServerID),
			Detail:        err.Error(),
			AttributePath: cty.GetAttrPath("private_ips"),
		}}
	}

	return nil
}

func ResourceInstancePrivateNICRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, _, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zone, pniID, _, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	pni, err := waitForPrivateNetworkInterface(ctx, instanceAPI, zone, pniID, d.Timeout(schema.TimeoutRead))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	err = identity.SetMultiPartIdentity(d, map[string]string{
		"zone":           zone.String(),
		"server_id":      pni.ServerID,
		"private_nic_id": pni.ID,
	}, "zone", "server_id", "private_nic_id")
	if err != nil {
		return diag.FromErr(err)
	}

	return setPrivateNICState(ctx, d, pni, m)
}

func ResourceInstancePrivateNICUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, _, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zone, pniID, _, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	needsUpdate := false
	updateReq := &instance.UpdatePrivateNetworkInterfaceRequest{
		Zone:                      zone,
		PrivateNetworkInterfaceID: pniID,
	}

	if d.HasChange("tags") {
		updateReq.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
		needsUpdate = true
	}

	if d.HasChange("security_group_id") {
		updateReq.SecurityGroupID = new(zonal.ExpandID(d.Get("security_group_id")).ID)
		needsUpdate = true
	}

	if needsUpdate {
		_, err := instanceAPI.UpdatePrivateNetworkInterface(
			updateReq,
			scw.WithContext(ctx),
		)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceInstancePrivateNICRead(ctx, d, m)
}

func ResourceInstancePrivateNICDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, _, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zone, pniID, serverID, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForPrivateNetworkInterface(ctx, instanceAPI, zone, pniID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	if serverID != "" {
		_, err = instanceAPI.DetachServerPrivateNetworkInterface(&instance.DetachServerPrivateNetworkInterfaceRequest{
			PrivateNetworkInterfaceID: pniID,
			ServerID:                  serverID,
			Zone:                      zone,
		}, scw.WithContext(ctx))
	} else {
		err = instanceAPI.DeletePrivateNetworkInterface(&instance.DeletePrivateNetworkInterfaceRequest{
			PrivateNetworkInterfaceID: pniID,
			Zone:                      zone,
		}, scw.WithContext(ctx))
	}

	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = waitForPrivateNetworkInterface(ctx, instanceAPI, zone, pniID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	err = instanceAPI.DeletePrivateNetworkInterface(&instance.DeletePrivateNetworkInterfaceRequest{
		PrivateNetworkInterfaceID: pniID,
		Zone:                      zone,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = waitForPrivateNetworkInterface(ctx, instanceAPI, zone, pniID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	return nil
}
