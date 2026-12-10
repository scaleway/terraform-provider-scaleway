package annotations_defaults

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
)

// WithDefaultBindings wraps an SDKv2 resource so that, after a successful
// Create or Update, the default annotation bindings of the resource's SRN are
// reconciled, the applied bindings are recorded in the resource
// default_annotations_applied attribute, and, before Delete, the recorded
// bindings are removed. Annotation failures produce warnings and never fail
// the resource operation. When the default annotations have drifted from the
// recorded previously applied bindings, CustomizeDiff marks default_annotations_applied as
// computed to force an in-place update. Resources without a computed top-level
// "srn" attribute are returned unchanged. Resources without the
// default_annotations_applied attribute are still reconciled, but their
// previously applied bindings are not recorded and drift detection is skipped.
// TODO: handle different error levels, set from a config attribute.
func WithDefaultBindings(r *schema.Resource) *schema.Resource {
	srnSchema, ok := r.SchemaMap()["srn"]
	if !ok || !srnSchema.Computed {
		return r
	}

	_, hasAnnotationsAppliedAttr := r.SchemaMap()[DefaultAnnotationsAppliedAttribute]

	w := *r

	if w.CreateContext != nil {
		original := w.CreateContext

		w.CreateContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			diags := original(ctx, d, m)
			if !diags.HasError() {
				diags = append(diags, reconcileDefaultBindingsDiags(ctx, d, m, hasAnnotationsAppliedAttr)...)
			}

			return diags
		}
	}

	if w.UpdateContext != nil {
		original := w.UpdateContext

		w.UpdateContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			diags := original(ctx, d, m)
			if !diags.HasError() {
				diags = append(diags, reconcileDefaultBindingsDiags(ctx, d, m, hasAnnotationsAppliedAttr)...)
			}

			return diags
		}
	}

	if w.DeleteContext != nil {
		original := w.DeleteContext

		w.DeleteContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			diags := deleteDefaultBindingsDiags(ctx, d, m)

			return append(diags, original(ctx, d, m)...)
		}
	}

	innerDiff := w.CustomizeDiff

	w.CustomizeDiff = func(ctx context.Context, d *schema.ResourceDiff, m any) error {
		if innerDiff != nil {
			if err := innerDiff(ctx, d, m); err != nil {
				return err
			}
		}

		return defaultAnnotationsCustomizeDiff(ctx, d, m, hasAnnotationsAppliedAttr)
	}

	return &w
}

// defaultAnnotationsCustomizeDiff marks the default_annotations_applied
// attribute as computed when the default annotations have drifted from the
// previously applied bindings in the state or from the live bindings,
// forcing an in-place update so the bindings are reconciled and the
// previously applied bindings are refreshed. The live
// binding listing is best effort: when it fails, only the name check applies.
// Resources without the default_annotations_applied attribute are skipped:
// their previously applied bindings cannot be recorded, so no update can be forced through it.
func defaultAnnotationsCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, m any, hasAnnotationsAppliedAttr bool) error {
	metaVal, ok := m.(*meta.Meta)
	if !ok || !hasAnnotationsAppliedAttr {
		return nil
	}

	if d.GetRawState().IsNull() || d.GetRawPlan().IsNull() {
		return nil
	}

	srn, _ := d.Get("srn").(string)
	if srn == "" {
		return nil
	}

	previouslyApplied := rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute))

	wishlist := metaVal.DefaultAnnotations()
	if len(previouslyApplied) == 0 && len(wishlist) == 0 {
		return nil
	}

	var (
		liveBindings []*annotationsSDK.Binding
		liveListed   bool
	)

	if len(previouslyApplied) > 0 {
		liveBindings, liveListed = listBindingsForSrn(ctx, annotationsSDK.NewAPI(metaVal.ScwClient()), srn)
	}

	if !DriftDetected(previouslyApplied, wishlist, liveBindings, liveListed) {
		return nil
	}

	return d.SetNewComputed(DefaultAnnotationsAppliedAttribute)
}

func previouslyApplied(d *schema.ResourceData) []AppliedAnnotation {
	old, _ := d.GetChange(DefaultAnnotationsAppliedAttribute)

	return rawToAppliedAnnotations(old)
}

func reconcileDefaultBindingsDiags(ctx context.Context, d *schema.ResourceData, m any, hasAnnotationsAppliedAttr bool) diag.Diagnostics {
	srn, _ := d.Get("srn").(string)
	if srn == "" {
		return nil
	}

	metaVal, ok := m.(*meta.Meta)
	if !ok {
		return nil
	}

	ensured, err := ReconcileDefaultBindingsForSrn(ctx, metaVal, srn, previouslyApplied(d))
	if ensured != nil && hasAnnotationsAppliedAttr {
		if diags := diag.FromErr(d.Set("default_annotations_applied", appliedAnnotationsToRaw(ensured))); diags.HasError() {
			return diags
		}
	}

	if err == nil {
		return nil
	}

	return diag.Diagnostics{{
		Severity: diag.Warning,
		Summary:  "Failed to apply default annotations",
		Detail:   err.Error(),
	}}
}

func deleteDefaultBindingsDiags(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	srn, _ := d.Get("srn").(string)
	if srn == "" {
		return nil
	}

	metaVal, ok := m.(*meta.Meta)
	if !ok {
		return nil
	}

	previouslyApplied := rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute))

	if err := DeleteDefaultBindingsForSrn(ctx, metaVal, srn, previouslyApplied); err != nil {
		return diag.Diagnostics{{
			Severity: diag.Warning,
			Summary:  "Failed to remove default annotation bindings",
			Detail:   err.Error(),
		}}
	}

	return nil
}
