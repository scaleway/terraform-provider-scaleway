package annotations_defaults

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkSchema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
)

type frameworkDefaultBindingsWrapper struct {
	inner              resource.Resource
	meta               *meta.Meta
	srnComputed        bool
	srnChecked         bool
	appliedAttr        bool
	appliedAttrChecked bool
}

// frameworkDefaultBindingsIdentityWrapper extends frameworkDefaultBindingsWrapper for
// inner resources that support identity. The Framework unconditionally queries
// IdentitySchema on every resource implementing resource.ResourceWithIdentity, so
// only the wrappers of identity resources implement the identity interfaces.
type frameworkDefaultBindingsIdentityWrapper struct {
	*frameworkDefaultBindingsWrapper
}

// WithDefaultBindingsFramework wraps a Framework resource factory so that, after
// a successful Create or Update, the default annotation bindings of the
// resource's SRN are reconciled, the applied bindings are recorded in the
// resource default_annotations_applied attribute, and, before Delete, the
// recorded bindings are removed. Annotation failures produce warnings and
// never fail the resource operation. When the default annotations have
// drifted from the recorded previously applied bindings, ModifyPlan marks
// default_annotations_applied as unknown to force an in-place update.
// Resources without a Computed "srn" attribute are no-ops. Resources without
// the default_annotations_applied attribute are still reconciled, but their
// previously applied bindings are not recorded and drift detection is skipped.
func WithDefaultBindingsFramework(factory func() resource.Resource) func() resource.Resource {
	return func() resource.Resource {
		inner := factory()

		base := &frameworkDefaultBindingsWrapper{inner: inner}

		if _, ok := inner.(resource.ResourceWithIdentity); ok {
			return &frameworkDefaultBindingsIdentityWrapper{frameworkDefaultBindingsWrapper: base}
		}

		return base
	}
}

func (w *frameworkDefaultBindingsWrapper) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	w.inner.Metadata(ctx, req, resp)
}

func (w *frameworkDefaultBindingsWrapper) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	w.inner.Schema(ctx, req, resp)
}

func (w *frameworkDefaultBindingsWrapper) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	w.inner.Create(ctx, req, resp)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(w.reconcileDiags(ctx, nil, &resp.State)...)
}

func (w *frameworkDefaultBindingsWrapper) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	w.inner.Read(ctx, req, resp)
}

func (w *frameworkDefaultBindingsWrapper) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	w.inner.Update(ctx, req, resp)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(w.reconcileDiags(ctx, w.appliedFromState(ctx, &req.State), &resp.State)...)
}

func (w *frameworkDefaultBindingsWrapper) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	srn := w.resourceSrn(ctx, &req.State)
	if srn != "" {
		if err := DeleteDefaultBindingsForSrn(ctx, w.meta, srn, w.appliedFromState(ctx, &req.State)); err != nil {
			resp.Diagnostics.AddWarning("Failed to remove default annotation bindings", err.Error())
		}
	}

	w.inner.Delete(ctx, req, resp)
}

func (w *frameworkDefaultBindingsWrapper) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if r, ok := w.inner.(resource.ResourceWithConfigure); ok {
		r.Configure(ctx, req, resp)
	}

	if m, ok := req.ProviderData.(*meta.Meta); ok {
		w.meta = m
	}
}

func (w *frameworkDefaultBindingsWrapper) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	inner, ok := w.inner.(resource.ResourceWithImportState)
	if !ok {
		var metaResp resource.MetadataResponse

		w.inner.Metadata(ctx, resource.MetadataRequest{}, &metaResp)

		resp.Diagnostics.AddError(
			"Resource Import Not Implemented",
			fmt.Sprintf("resource %s does not support import", metaResp.TypeName),
		)

		return
	}

	inner.ImportState(ctx, req, resp)
}

func (w *frameworkDefaultBindingsWrapper) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r, ok := w.inner.(resource.ResourceWithModifyPlan); ok {
		r.ModifyPlan(ctx, req, resp)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	w.forceDefaultAnnotationsDiff(ctx, &req.State, &req.Plan, &resp.Plan)
}

func (w *frameworkDefaultBindingsWrapper) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	if r, ok := w.inner.(resource.ResourceWithUpgradeState); ok {
		return r.UpgradeState(ctx)
	}

	return nil
}

func (w *frameworkDefaultBindingsWrapper) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	if r, ok := w.inner.(resource.ResourceWithConfigValidators); ok {
		return r.ConfigValidators(ctx)
	}

	return nil
}

func (w *frameworkDefaultBindingsWrapper) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r, ok := w.inner.(resource.ResourceWithValidateConfig); ok {
		r.ValidateConfig(ctx, req, resp)
	}
}

func (w *frameworkDefaultBindingsWrapper) MoveState(ctx context.Context) []resource.StateMover {
	if r, ok := w.inner.(resource.ResourceWithMoveState); ok {
		return r.MoveState(ctx)
	}

	return nil
}

func (w *frameworkDefaultBindingsIdentityWrapper) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	w.inner.(resource.ResourceWithIdentity).IdentitySchema(ctx, req, resp)
}

func (w *frameworkDefaultBindingsIdentityWrapper) UpgradeIdentity(ctx context.Context) map[int64]resource.IdentityUpgrader {
	if r, ok := w.inner.(resource.ResourceWithUpgradeIdentity); ok {
		return r.UpgradeIdentity(ctx)
	}

	return nil
}

func (w *frameworkDefaultBindingsWrapper) resourceSrn(ctx context.Context, state *tfsdk.State) string {
	if w.meta == nil || !w.hasComputedSrn(ctx) {
		return ""
	}

	return stateStringAttribute(ctx, state, "srn")
}

// forceDefaultAnnotationsDiff marks the default_annotations_applied attribute
// as unknown when the default annotations have drifted from the previously
// applied bindings in the state or from the live bindings, forcing an
// in-place update so the bindings are reconciled and the previously applied
// bindings are refreshed.
func (w *frameworkDefaultBindingsWrapper) forceDefaultAnnotationsDiff(ctx context.Context, state *tfsdk.State, plan, respPlan *tfsdk.Plan) {
	if w.meta == nil || !w.hasComputedSrn(ctx) || !w.hasAppliedAttr(ctx) {
		return
	}

	if state.Raw.IsNull() || plan.Raw.IsNull() {
		return
	}

	srn := stateStringAttribute(ctx, state, "srn")
	if srn == "" {
		return
	}

	previouslyApplied := w.appliedFromState(ctx, state)

	wishlist := w.meta.DefaultAnnotations()
	if len(previouslyApplied) == 0 && len(wishlist) == 0 {
		return
	}

	var (
		liveBindings []*annotationsSDK.Binding
		liveListed   bool
	)

	if len(previouslyApplied) > 0 {
		liveBindings, liveListed = listBindingsForSrn(ctx, annotationsSDK.NewAPI(w.meta.ScwClient()), srn)
	}

	if !DriftDetected(previouslyApplied, wishlist, liveBindings, liveListed) {
		return
	}

	respPlan.SetAttribute(ctx, path.Root(DefaultAnnotationsAppliedAttribute), DefaultAnnotationsAppliedUnknownFw())
}

// reconcileDiags reconciles the default annotation bindings of the resource
// whose state is being written, and records the applied bindings in the
// default_annotations_applied attribute. previouslyApplied is the content of
// the attribute in the previous state (nil on Create): it is kept in state
// when the reconciliation fails, so that the next plan forces a retry.
func (w *frameworkDefaultBindingsWrapper) reconcileDiags(ctx context.Context, previouslyApplied []AppliedAnnotation, state *tfsdk.State) diag.Diagnostics {
	srn := w.resourceSrn(ctx, state)
	if srn == "" {
		return nil
	}

	ensured, err := ReconcileDefaultBindingsForSrn(ctx, w.meta, srn, previouslyApplied)
	if ensured != nil && w.hasAppliedAttr(ctx) {
		diags := state.SetAttribute(ctx, path.Root(DefaultAnnotationsAppliedAttribute), appliedAnnotationsToFramework(ensured))
		if diags.HasError() {
			return diags
		}
	}

	if err == nil {
		return nil
	}

	return diag.Diagnostics{diag.NewWarningDiagnostic("Failed to apply default annotations", err.Error())}
}

func (w *frameworkDefaultBindingsWrapper) appliedFromState(ctx context.Context, state *tfsdk.State) []AppliedAnnotation {
	if state == nil || state.Raw.IsNull() || !w.hasComputedSrn(ctx) {
		return nil
	}

	var models []AppliedAnnotationModel

	diags := state.GetAttribute(ctx, path.Root(DefaultAnnotationsAppliedAttribute), &models)
	if diags.HasError() {
		return nil
	}

	return modelsToAppliedAnnotations(models)
}

func (w *frameworkDefaultBindingsWrapper) hasComputedSrn(ctx context.Context) bool {
	if w.srnChecked {
		return w.srnComputed
	}

	w.srnChecked = true

	var schemaResp resource.SchemaResponse

	w.inner.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	if schemaResp.Diagnostics.HasError() {
		return false
	}

	attr, ok := schemaResp.Schema.Attributes["srn"]
	if !ok {
		return false
	}

	strAttr, ok := attr.(frameworkSchema.StringAttribute)

	w.srnComputed = ok && strAttr.Computed

	return w.srnComputed
}

// hasAppliedAttr reports whether the inner resource schema declares the
// default_annotations_applied attribute.
func (w *frameworkDefaultBindingsWrapper) hasAppliedAttr(ctx context.Context) bool {
	if w.appliedAttrChecked {
		return w.appliedAttr
	}

	w.appliedAttrChecked = true

	var schemaResp resource.SchemaResponse

	w.inner.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	if schemaResp.Diagnostics.HasError() {
		return false
	}

	_, w.appliedAttr = schemaResp.Schema.Attributes[DefaultAnnotationsAppliedAttribute]

	return w.appliedAttr
}

func stateStringAttribute(ctx context.Context, state *tfsdk.State, attr string) string {
	if state == nil || state.Raw.IsNull() {
		return ""
	}

	var s string

	diags := state.GetAttribute(ctx, path.Root(attr), &s)
	if diags.HasError() {
		return ""
	}

	return s
}

var (
	_ resource.Resource                     = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithConfigure        = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithImportState      = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithModifyPlan       = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithUpgradeState     = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithConfigValidators = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithValidateConfig   = (*frameworkDefaultBindingsWrapper)(nil)
	_ resource.ResourceWithMoveState        = (*frameworkDefaultBindingsWrapper)(nil)

	_ resource.ResourceWithIdentity        = (*frameworkDefaultBindingsIdentityWrapper)(nil)
	_ resource.ResourceWithUpgradeIdentity = (*frameworkDefaultBindingsIdentityWrapper)(nil)
)
