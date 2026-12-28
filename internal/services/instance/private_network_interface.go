package instance

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	instance "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	scwtypes "github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

var (
	_ resource.Resource                = (*PrivateNetworkInterfaceResource)(nil)
	_ resource.ResourceWithConfigure   = (*PrivateNetworkInterfaceResource)(nil)
	_ resource.ResourceWithImportState = (*PrivateNetworkInterfaceResource)(nil)
)

func NewPrivateNetworkInterfaceResource() resource.Resource {
	return &PrivateNetworkInterfaceResource{}
}

type PrivateNetworkInterfaceResource struct {
	api  *instance.API
	meta *meta.Meta
}

type privateNetworkInterfaceResourceModel struct {
	ID               types.String `tfsdk:"id"`
	PrivateNetworkID types.String `tfsdk:"private_network_id"`
	ServerID         types.String `tfsdk:"server_id"`
	SecurityGroupID  types.String `tfsdk:"security_group_id"`
	MacAddress       types.String `tfsdk:"mac_address"`
	Tags             types.List   `tfsdk:"tags"`
	PrivateIPs       types.List   `tfsdk:"private_ips"`
	IPIDs            types.Set    `tfsdk:"ip_ids"`
	Status           types.String `tfsdk:"status"`
	CreatedAt        types.String `tfsdk:"created_at"`
	UpdatedAt        types.String `tfsdk:"updated_at"`
	ProjectID        types.String `tfsdk:"project_id"`
	Zone             types.String `tfsdk:"zone"`
	SRN              types.String `tfsdk:"srn"`
}

func (r *PrivateNetworkInterfaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_instance_private_network_interface"
}

func (r *PrivateNetworkInterfaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Scaleway Instance Private Network Interface.",
		Description:         "Manages a Scaleway Instance Private Network Interface.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the private network interface, in the `{zone}/{id}` format.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"private_network_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the private network the private network interface is attached to.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					verify.IsStringUUIDOrUUIDWithRegion(),
				},
			},
			"server_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The ID of the server the private network interface is attached to.",
				Validators: []validator.String{
					verify.IsStringUUIDOrUUIDWithZone(),
				},
			},
			"security_group_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The ID of the security group associated with the private network interface.",
				Validators: []validator.String{
					verify.IsStringUUIDOrUUIDWithZone(),
				},
			},
			"mac_address": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The MAC address of the private network interface.",
			},
			"tags": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The tags associated with the private network interface.",
			},
			"ip_ids": schema.SetAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "IPAM IDs of a pre-reserved IP addresses to assign to the Instance in the requested private network",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplaceIfConfigured(),
				},
				Validators: []validator.Set{
					verify.SetElemIsStringUUIDOrUUIDWithRegion(),
				},
			},
			// Computed
			"private_ips": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "List of private IPv4 and IPv6 addresses associated with the resource",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the IP address resource",
						},
						"address": schema.StringAttribute{
							Computed:    true,
							Description: "The private IP address",
						},
					},
				},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Current status of the private network interface",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The creation timestamp of the Instance Private Network Interface.",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The last update timestamp of the Instance Private Network Interface.",
			},
			"project_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The project ID the Instance Private Network Interface belongs to. Defaults to the provider's project ID.",
				Validators: []validator.String{
					verify.IsStringUUID(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"zone": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The zone the Instance Private Network Interface is in.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"srn": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The Scaleway Resource Name (SRN) of the Instance Private Network Interface.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *PrivateNetworkInterfaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	m, ok := req.ProviderData.(*meta.Meta)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *meta.Meta, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.meta = m
	r.api = instance.NewAPI(r.meta.ScwClient())
}

func (r *PrivateNetworkInterfaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data privateNetworkInterfaceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, err := meta.ExtractFrameworkZone(data.Zone, r.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve zone", err.Error())

		return
	}

	projectID, err := meta.ExtractFrameworkProjectID(data.ProjectID, r.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve project ID", err.Error())

		return
	}

	privateNetworkID := scwtypes.ExpandRawID(data.PrivateNetworkID, "private_network_id", &resp.Diagnostics)
	if resp.Diagnostics.HasError() || privateNetworkID == nil {
		return
	}

	createReq := &instance.CreatePrivateNetworkInterfaceRequest{
		Zone:             zone,
		ProjectID:        projectID,
		PrivateNetworkID: *privateNetworkID,
	}

	createReq.ServerID = scwtypes.ExpandRawID(data.ServerID, "server_id", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq.Tags = scwtypes.ExpandStringList(ctx, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq.IPIDs = expandIPIDs(ctx, data.IPIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq.SecurityGroupID = scwtypes.ExpandRawID(data.SecurityGroupID, "security_group_id", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	pni, err := r.api.CreatePrivateNetworkInterface(createReq, scw.WithContext(ctx))
	if err != nil {
		resp.Diagnostics.AddError("Failed to create private network interface", err.Error())

		return
	}

	pni, err = waitForPrivateNetworkInterface(ctx, r.api, zone, pni.ID, defaultInstancePrivateNetworkInterfaceWaitTimeout)
	if err != nil {
		resp.Diagnostics.AddError("Failed to wait for private network interface after creation", err.Error())

		return
	}

	state := flattenPrivateNetworkInterface(ctx, r.meta, pni, req, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func flattenPrivateNetworkInterface(ctx context.Context, m *meta.Meta, pni *instance.PrivateNetworkInterface, reference any, diags *diag.Diagnostics) any {
	model := privateNetworkInterfaceResourceModel{
		ID:         types.StringValue(zonal.NewIDString(pni.Zone, pni.ID)),
		MacAddress: types.StringValue(pni.MacAddress),
		Status:     types.StringValue(pni.Status.String()),
		ProjectID:  types.StringValue(pni.ProjectID),
		Zone:       types.StringValue(pni.Zone.String()),
		SRN:        types.StringValue(pni.Srn),
	}

	region, _ := pni.Zone.Region()

	if scwtypes.IDUsesRegionalFormat(ctx, reference, path.Root("private_network_id"), diags) {
		model.PrivateNetworkID = types.StringValue(regional.NewIDString(region, pni.PrivateNetworkID))
	} else {
		model.PrivateNetworkID = types.StringValue(pni.PrivateNetworkID)
	}

	if pni.ServerID != "" {
		if scwtypes.IDUsesZonedFormat(ctx, reference, path.Root("server_id"), diags) {
			model.ServerID = types.StringValue(zonal.NewIDString(pni.Zone, pni.ServerID))
		} else {
			model.ServerID = types.StringValue(pni.ServerID)
		}
	}

	if pni.SecurityGroupID != "" {
		if scwtypes.IDUsesZonedFormat(ctx, reference, path.Root("security_group_id"), diags) {
			model.SecurityGroupID = types.StringValue(zonal.NewIDString(pni.Zone, pni.SecurityGroupID))
		} else {
			model.SecurityGroupID = types.StringValue(pni.SecurityGroupID)
		}
	}

	ipIDs, d := scwtypes.FlattenIDSet(ctx, "ip_ids", pni.IPIDs, region.String(), reference)
	diags.Append(d...)

	model.IPIDs = ipIDs

	tagList, d := scwtypes.FlattenStringList(ctx, "tags", pni.Tags, reference)
	diags.Append(d...)

	model.Tags = tagList

	if pni.CreatedAt != nil {
		model.CreatedAt = types.StringValue(pni.CreatedAt.Format("2006-01-02T15:04:05Z07:00"))
	} else {
		model.CreatedAt = types.StringNull()
	}

	if pni.UpdatedAt != nil {
		model.UpdatedAt = types.StringValue(pni.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"))
	} else {
		model.UpdatedAt = types.StringNull()
	}

	// Get private NIC's private IPs if possible
	privateIPList, d := flattenPrivateIPs(ctx, pni, reference, m)
	diags.Append(d...)

	model.PrivateIPs = privateIPList

	return model
}

func (r *PrivateNetworkInterfaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateNetworkInterfaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, id, err := zonal.ParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse private network interface ID", err.Error())

		return
	}

	pni, err := r.api.GetPrivateNetworkInterface(&instance.GetPrivateNetworkInterfaceRequest{
		Zone:                      zone,
		PrivateNetworkInterfaceID: id,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			resp.State.RemoveResource(ctx)

			return
		}

		resp.Diagnostics.AddError("Failed to read private network interface", err.Error())

		return
	}

	newState := flattenPrivateNetworkInterface(ctx, r.meta, pni, req, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *PrivateNetworkInterfaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var (
		plan  privateNetworkInterfaceResourceModel
		state privateNetworkInterfaceResourceModel
	)

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, id, err := zonal.ParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse private network interface ID for update", err.Error())

		return
	}

	updateReq := &instance.UpdatePrivateNetworkInterfaceRequest{
		Zone:                      zone,
		PrivateNetworkInterfaceID: id,
	}
	hasChanges := false

	if !plan.Tags.Equal(state.Tags) {
		updateReq.Tags = new(scwtypes.ExpandUpdatedStringList(ctx, plan.Tags, &resp.Diagnostics))
		if resp.Diagnostics.HasError() {
			return
		}

		hasChanges = true
	}

	if !plan.SecurityGroupID.Equal(state.SecurityGroupID) {
		newSGID := scwtypes.ExpandRawID(plan.SecurityGroupID, "security_group_id", &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}

		updateReq.SecurityGroupID = newSGID
		if newSGID == nil && !state.SecurityGroupID.IsNull() {
			updateReq.SecurityGroupID = new("")
		}

		hasChanges = true
	}

	// Update private network interface

	var pni *instance.PrivateNetworkInterface

	if hasChanges {
		_, err = r.api.UpdatePrivateNetworkInterface(updateReq, scw.WithContext(ctx))
		if err != nil {
			resp.Diagnostics.AddError("Failed to update private network interface", err.Error())

			return
		}
	}

	// Attach and/or detach server

	if !plan.ServerID.Equal(state.ServerID) {
		newServerID := scwtypes.ExpandRawID(plan.ServerID, "server_id", &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}

		currentServerID := scwtypes.ExpandRawID(state.ServerID, "server_id", &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}

		if currentServerID != nil && currentServerID != newServerID {
			_, err = r.api.DetachServerPrivateNetworkInterface(&instance.DetachServerPrivateNetworkInterfaceRequest{
				Zone:                      zone,
				PrivateNetworkInterfaceID: id,
				ServerID:                  *currentServerID,
			}, scw.WithContext(ctx))
			if err != nil {
				if !httperrors.Is404(err) {
					resp.Diagnostics.AddError(
						"Failed to detach private network interface from server "+*currentServerID,
						err.Error())

					return
				}
			} else {
				_, err = waitForPrivateNetworkInterface(ctx, r.api, zone, id, defaultInstancePrivateNetworkInterfaceWaitTimeout)
				if err != nil {
					resp.Diagnostics.AddError(
						"Failed to wait for private network interface after detach from server "+*currentServerID,
						err.Error())

					return
				}
			}
		}

		if newServerID != nil && newServerID != currentServerID {
			_, err = r.api.AttachServerPrivateNetworkInterface(&instance.AttachServerPrivateNetworkInterfaceRequest{
				Zone:                      zone,
				PrivateNetworkInterfaceID: id,
				ServerID:                  *newServerID,
			}, scw.WithContext(ctx))
			if err != nil {
				resp.Diagnostics.AddError("Failed to attach private network interface to server", err.Error())

				return
			}
		}
	}

	pni, err = waitForPrivateNetworkInterface(ctx, r.api, zone, id, defaultInstancePrivateNetworkInterfaceWaitTimeout)
	if err != nil {
		resp.Diagnostics.AddError("Failed to wait for private network interface after update", err.Error())

		return
	}

	newState := flattenPrivateNetworkInterface(ctx, r.meta, pni, req, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *PrivateNetworkInterfaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateNetworkInterfaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, id, err := zonal.ParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse private network interface ID", err.Error())

		return
	}

	pni, err := waitForPrivateNetworkInterface(ctx, r.api, zone, id, defaultInstancePrivateNetworkInterfaceWaitTimeout)
	if err != nil {
		if httperrors.Is404(err) {
			return
		}

		resp.Diagnostics.AddError("Failed to wait for private network interface before deletion", err.Error())

		return
	}

	var action string

	if pni.ServerID != "" {
		action = "detach and delete"
		_, err = r.api.DetachAndDeletePrivateNetworkInterface(&instance.DetachAndDeletePrivateNetworkInterfaceRequest{
			Zone:                      zone,
			PrivateNetworkInterfaceID: id,
		}, scw.WithContext(ctx))
	} else {
		action = "delete"
		err = r.api.DeletePrivateNetworkInterface(&instance.DeletePrivateNetworkInterfaceRequest{
			Zone:                      zone,
			PrivateNetworkInterfaceID: id,
		}, scw.WithContext(ctx))
	}

	if err != nil {
		if httperrors.Is404(err) {
			return
		}

		resp.Diagnostics.AddError(fmt.Sprintf("Failed to %s private network interface", action), err.Error())

		return
	}

	_, err = waitForPrivateNetworkInterface(ctx, r.api, zone, id, defaultInstancePrivateNetworkInterfaceWaitTimeout)
	if err != nil {
		if httperrors.Is404(err) {
			return
		}

		resp.Diagnostics.AddError("Failed to wait for private network interface after "+action, err.Error())

		return
	}
}

func (r *PrivateNetworkInterfaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	zone, id, err := zonal.ParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse import ID", "Expected format: {zone}/{id}. "+err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), zonal.NewIDString(zone, id))...)
}
