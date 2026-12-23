package lb

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	lbSDK "github.com/scaleway/scaleway-sdk-go/api/lb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity/framework"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/lb_frontend_certificate_resource.md
var frontendCertificateResourceDescription string

var (
	_ resource.Resource                = (*FrontendCertificateResource)(nil)
	_ resource.ResourceWithConfigure   = (*FrontendCertificateResource)(nil)
	_ resource.ResourceWithImportState = (*FrontendCertificateResource)(nil)
	_ resource.ResourceWithIdentity    = (*FrontendCertificateResource)(nil)
)

// frontendLocks serializes read-modify-write cycles on a frontend's certificate list,
// as several associations on the same frontend can be applied concurrently
var frontendLocks sync.Map

func lockFrontend(frontendID string) func() {
	mu, _ := frontendLocks.LoadOrStore(frontendID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()

	return mu.(*sync.Mutex).Unlock
}

func NewFrontendCertificateResource() resource.Resource {
	return &FrontendCertificateResource{}
}

type FrontendCertificateResource struct {
	api  *lbSDK.ZonedAPI
	meta *meta.Meta
}

type frontendCertificateResourceModel struct {
	ID            types.String   `tfsdk:"id"`
	FrontendID    types.String   `tfsdk:"frontend_id"`
	CertificateID types.String   `tfsdk:"certificate_id"`
	Zone          types.String   `tfsdk:"zone"`
	Timeouts      timeouts.Value `tfsdk:"timeouts"`
}

type frontendCertificateResourceIdentityModel struct {
	Zone          types.String `tfsdk:"zone"`
	FrontendID    types.String `tfsdk:"frontend_id"`
	CertificateID types.String `tfsdk:"certificate_id"`
}

func (r *FrontendCertificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lb_frontend_certificate"
}

func (r *FrontendCertificateResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: frontendCertificateResourceDescription,
		Description:         frontendCertificateResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the association, in the format `{zone}/{frontend_id}/{certificate_id}`",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"frontend_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the load balancer frontend",
				Validators: []validator.String{
					verify.IsStringUUIDOrUUIDWithZone(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"certificate_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the load balancer certificate to bind to the frontend",
				Validators: []validator.String{
					verify.IsStringUUIDOrUUIDWithZone(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"zone": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The zone of the frontend. Defaults to the zone of `frontend_id`, or the provider zone",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Read:   true,
				Delete: true,
			}),
		},
	}
}

func (r *FrontendCertificateResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = framework.CompositeZonal("frontend_id", "certificate_id")
}

func (r *FrontendCertificateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.api = lbSDK.NewZonedAPI(r.meta.ScwClient())
}

func (r *FrontendCertificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan frontendCertificateResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, frontendID, err := zonal.ParseID(plan.FrontendID.ValueString())
	if err != nil {
		frontendID = plan.FrontendID.ValueString()

		zone, err = meta.ExtractFrameworkZone(plan.Zone, r.meta.ScwClient())
		if err != nil {
			resp.Diagnostics.AddError("Failed to resolve zone", err.Error())

			return
		}
	}

	certificateID := locality.ExpandID(plan.CertificateID.ValueString())

	timeout, diags := plan.Timeouts.Create(ctx, defaultLbLbTimeout)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	_, err = waitForCertificate(ctx, r.api, zone, certificateID, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Failed waiting for lb certificate", err.Error())

		return
	}

	unlock := lockFrontend(frontendID)
	defer unlock()

	frontend, err := r.api.GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
		Zone:       zone,
		FrontendID: frontendID,
	}, scw.WithContext(ctx))
	if err != nil {
		resp.Diagnostics.AddError("Failed to get lb frontend", err.Error())

		return
	}

	if !slices.Contains(frontend.CertificateIDs, certificateID) {
		_, err = waitForLB(ctx, r.api, zone, frontend.LB.ID, timeout)
		if err != nil {
			resp.Diagnostics.AddError("Failed waiting for lb", err.Error())

			return
		}

		_, err = updateFrontendCertificates(ctx, r.api, zone, frontend, append(frontend.CertificateIDs, certificateID))
		if err != nil {
			resp.Diagnostics.AddError("Failed to bind certificate to lb frontend", err.Error())

			return
		}

		_, err = waitForLB(ctx, r.api, zone, frontend.LB.ID, timeout)
		if err != nil {
			resp.Diagnostics.AddError("Failed waiting for lb", err.Error())

			return
		}
	}

	plan.ID = types.StringValue(zonal.NewNestedIDString(zone, frontendID, certificateID))
	plan.Zone = types.StringValue(zone.String())

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, frontendCertificateResourceIdentityModel{
		Zone:          types.StringValue(zone.String()),
		FrontendID:    types.StringValue(frontendID),
		CertificateID: types.StringValue(certificateID),
	})...)
}

func (r *FrontendCertificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state frontendCertificateResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, certificateID, frontendID, err := zonal.ParseNestedID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse lb frontend certificate ID", err.Error())

		return
	}

	frontend, err := r.api.GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
		Zone:       zone,
		FrontendID: frontendID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			resp.State.RemoveResource(ctx)

			return
		}

		resp.Diagnostics.AddError("Failed to get lb frontend", err.Error())

		return
	}

	if !slices.Contains(frontend.CertificateIDs, certificateID) {
		resp.State.RemoveResource(ctx)

		return
	}

	if locality.ExpandID(state.FrontendID.ValueString()) != frontendID {
		state.FrontendID = types.StringValue(zonal.NewIDString(zone, frontendID))
	}

	if locality.ExpandID(state.CertificateID.ValueString()) != certificateID {
		state.CertificateID = types.StringValue(zonal.NewIDString(zone, certificateID))
	}

	state.Zone = types.StringValue(zone.String())

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, frontendCertificateResourceIdentityModel{
		Zone:          types.StringValue(zone.String()),
		FrontendID:    types.StringValue(frontendID),
		CertificateID: types.StringValue(certificateID),
	})...)
}

func (r *FrontendCertificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan frontendCertificateResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FrontendCertificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state frontendCertificateResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	zone, certificateID, frontendID, err := zonal.ParseNestedID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to parse lb frontend certificate ID", err.Error())

		return
	}

	timeout, diags := state.Timeouts.Delete(ctx, defaultLbLbTimeout)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	unlock := lockFrontend(frontendID)
	defer unlock()

	frontend, err := r.api.GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
		Zone:       zone,
		FrontendID: frontendID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			return
		}

		resp.Diagnostics.AddError("Failed to get lb frontend", err.Error())

		return
	}

	if !slices.Contains(frontend.CertificateIDs, certificateID) {
		return
	}

	_, err = waitForLB(ctx, r.api, zone, frontend.LB.ID, timeout)
	if err != nil {
		if httperrors.Is404(err) {
			return
		}

		resp.Diagnostics.AddError("Failed waiting for lb", err.Error())

		return
	}

	certificateIDs := slices.DeleteFunc(slices.Clone(frontend.CertificateIDs), func(id string) bool {
		return id == certificateID
	})

	_, err = updateFrontendCertificates(ctx, r.api, zone, frontend, certificateIDs)
	if err != nil && !httperrors.Is404(err) {
		resp.Diagnostics.AddError("Failed to unbind certificate from lb frontend", err.Error())

		return
	}

	_, err = waitForLB(ctx, r.api, zone, frontend.LB.ID, timeout)
	if err != nil && !httperrors.Is404(err) {
		resp.Diagnostics.AddError("Failed waiting for lb", err.Error())
	}
}

func (r *FrontendCertificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID

	if id == "" {
		var identity frontendCertificateResourceIdentityModel

		resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)

		if resp.Diagnostics.HasError() {
			return
		}

		id = zonal.NewNestedIDString(scw.Zone(identity.Zone.ValueString()), identity.FrontendID.ValueString(), identity.CertificateID.ValueString())
	}

	zone, certificateID, frontendID, err := zonal.ParseNestedID(id)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone"), zone.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("frontend_id"), zonal.NewIDString(zone, frontendID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("certificate_id"), zonal.NewIDString(zone, certificateID))...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, frontendCertificateResourceIdentityModel{
		Zone:          types.StringValue(zone.String()),
		FrontendID:    types.StringValue(frontendID),
		CertificateID: types.StringValue(certificateID),
	})...)
}
