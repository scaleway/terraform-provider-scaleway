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
			Create:  schema.DefaultTimeout(defaultInstancePrivateNICWaitTimeout),
			Read:    schema.DefaultTimeout(defaultInstancePrivateNICWaitTimeout),
			Update:  schema.DefaultTimeout(defaultInstancePrivateNICWaitTimeout),
			Delete:  schema.DefaultTimeout(defaultInstancePrivateNICWaitTimeout),
			Default: schema.DefaultTimeout(defaultInstancePrivateNICWaitTimeout),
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

	privateNIC, err := instanceAPI.CreatePrivateNetworkInterface(
		createPrivateNICRequest,
		scw.WithContext(ctx),
	)
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = waitForPrivateNIC(ctx, instanceAPI, zone, privateNIC.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	err = identity.SetMultiPartIdentity(d, map[string]string{
		"zone":           zone.String(),
		"server_id":      privateNIC.ServerID,
		"private_nic_id": privateNIC.ID,
	}, "zone", "server_id", "private_nic_id")
	if err != nil {
		return diag.FromErr(err)
	}

	return setPrivateNICState(ctx, d, privateNIC, zone, m)
}

func setPrivateNICState(ctx context.Context, d *schema.ResourceData, privateNIC *instance.PrivateNetworkInterface, zone scw.Zone, m any) diag.Diagnostics {
	region, err := zone.Region()
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("zone", zone)
	_ = d.Set("private_network_id", regional.NewIDString(region, privateNIC.PrivateNetworkID))
	_ = d.Set("mac_address", privateNIC.MacAddress)
	_ = d.Set("project_id", privateNIC.ProjectID)
	_ = d.Set("srn", privateNIC.Srn)
	_ = d.Set("status", privateNIC.Status)

	if len(privateNIC.Tags) > 0 {
		_ = d.Set("tags", privateNIC.Tags)
	}

	if privateNIC.ServerID != "" {
		_ = d.Set("server_id", zonal.NewIDString(zone, privateNIC.ServerID))
	} else {
		_ = d.Set("server_id", "")
	}

	if privateNIC.SecurityGroupID != "" {
		_ = d.Set("security_group_id", zonal.NewIDString(zone, privateNIC.SecurityGroupID))
	} else {
		_ = d.Set("security_group_id", "")
	}

	// Get private NIC's private IPs if possible
	diags := diag.Diagnostics{}
	resourceType := ipamAPI.ResourceTypeInstancePrivateNic
	opts := &ipam.GetResourcePrivateIPsOptions{
		ResourceID:       &privateNIC.ID,
		ResourceType:     new(resourceType),
		PrivateNetworkID: &privateNIC.PrivateNetworkID,
		ProjectID:        &privateNIC.ProjectID,
	}

	privateIPs, err := ipam.GetResourcePrivateIPs(ctx, m, region, opts)

	switch {
	case err == nil:
		_ = d.Set("private_ips", privateIPs)
	case httperrors.Is403(err):
		diags = append(diags, diag.Diagnostic{
			Severity:      diag.Warning,
			Summary:       "Unauthorized to read private NIC's private IPs, please check your IAM permissions",
			Detail:        err.Error(),
			AttributePath: cty.GetAttrPath("private_ips"),
		})
	default:
		diags = append(diags, diag.Diagnostic{
			Severity:      diag.Warning,
			Summary:       fmt.Sprintf("Unable to get private IPs for pnic %s (server_id: %s)", privateNIC.ID, privateNIC.ServerID),
			Detail:        err.Error(),
			AttributePath: cty.GetAttrPath("private_ips"),
		})
	}

	return diags
}

func ResourceInstancePrivateNICRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, _, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zone, privateNICID, createServerID, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	privateNIC, err := waitForPrivateNIC(ctx, instanceAPI, zone, privateNICID, d.Timeout(schema.TimeoutRead))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	// The identity and the ID keep the server set at creation: a private NIC created
	// without server_id can be attached later by scaleway_instance_server.private_nic_ids,
	// and the identity must not change on read.
	err = identity.SetMultiPartIdentity(d, map[string]string{
		"zone":           zone.String(),
		"server_id":      createServerID,
		"private_nic_id": privateNIC.ID,
	}, "zone", "server_id", "private_nic_id")
	if err != nil {
		return diag.FromErr(err)
	}

	diags := setPrivateNICState(ctx, d, privateNIC, zone, m)

	// A private NIC created without server_id reports no server_id, whatever its attachment,
	// so that an attachment made by scaleway_instance_server.private_nic_ids does not plan a replacement.
	if createServerID == "" {
		_ = d.Set("server_id", "")
	}

	return diags
}

func ResourceInstancePrivateNICUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, _, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	zone, privateNICID, _, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	needsUpdate := false
	updateReq := &instance.UpdatePrivateNetworkInterfaceRequest{
		Zone:                      zone,
		PrivateNetworkInterfaceID: privateNICID,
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

	zone, privateNICID, _, err := zonal.ParseNestedID(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	privateNIC, err := waitForPrivateNIC(ctx, instanceAPI, zone, privateNICID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	// The server comes from the API, not from the ID: the ID keeps the server set at creation.
	if privateNIC.ServerID != "" {
		_, err = instanceAPI.DetachServerPrivateNetworkInterface(&instance.DetachServerPrivateNetworkInterfaceRequest{
			PrivateNetworkInterfaceID: privateNICID,
			ServerID:                  privateNIC.ServerID,
			Zone:                      zone,
		}, scw.WithContext(ctx))
	} else {
		err = instanceAPI.DeletePrivateNetworkInterface(&instance.DeletePrivateNetworkInterfaceRequest{
			PrivateNetworkInterfaceID: privateNICID,
			Zone:                      zone,
		}, scw.WithContext(ctx))
	}

	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = waitForPrivateNIC(ctx, instanceAPI, zone, privateNICID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	err = instanceAPI.DeletePrivateNetworkInterface(&instance.DeletePrivateNetworkInterfaceRequest{
		PrivateNetworkInterfaceID: privateNICID,
		Zone:                      zone,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	_, err = waitForPrivateNIC(ctx, instanceAPI, zone, privateNICID, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	return nil
}
