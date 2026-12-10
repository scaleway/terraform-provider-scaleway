package annotations_defaults

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSDKv2Resource() *schema.Resource {
	return &schema.Resource{
		Schema: map[string]*schema.Schema{
			"srn": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "",
			},
			DefaultAnnotationsAppliedAttribute: DefaultAnnotationsAppliedAttributeSDKv2(),
		},
		CreateContext: func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			d.SetId("test-id")

			return diag.FromErr(d.Set("srn", testTargetSrn))
		},
		UpdateContext: func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			return nil
		},
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			return nil
		},
	}
}

var testSDKv2AppliedElemType = cty.Object(map[string]cty.Type{
	"binding_id": cty.String,
	"key_name":   cty.String,
	"value_name": cty.String,
})

var testSDKv2AppliedAttrType = cty.List(testSDKv2AppliedElemType)

var testSDKv2ObjectType = cty.Object(map[string]cty.Type{
	"srn":                              cty.String,
	DefaultAnnotationsAppliedAttribute: testSDKv2AppliedAttrType,
})

func testSDKv2RawObject(srn string, previouslyApplied []AppliedAnnotation) cty.Value {
	applied := cty.NullVal(testSDKv2AppliedAttrType)

	if len(previouslyApplied) > 0 {
		elems := make([]cty.Value, len(previouslyApplied))
		for i, e := range previouslyApplied {
			elems[i] = cty.ObjectVal(map[string]cty.Value{
				"binding_id": cty.StringVal(e.BindingID),
				"key_name":   cty.StringVal(e.KeyName),
				"value_name": cty.StringVal(e.ValueName),
			})
		}

		applied = cty.ListVal(elems)
	}

	return cty.ObjectVal(map[string]cty.Value{
		"srn":                              cty.StringVal(srn),
		DefaultAnnotationsAppliedAttribute: applied,
	})
}

// testSDKv2DiffState builds an InstanceState with a non-null state and plan
// (a regular update) carrying the given previously applied bindings.
func testSDKv2DiffState(srn string, previouslyApplied []AppliedAnnotation) *terraform.InstanceState {
	attrs := map[string]string{"srn": srn}
	if len(previouslyApplied) > 0 {
		attrs[DefaultAnnotationsAppliedAttribute+".#"] = strconv.Itoa(len(previouslyApplied))
		for i, e := range previouslyApplied {
			prefix := fmt.Sprintf("%s.%d.", DefaultAnnotationsAppliedAttribute, i)
			attrs[prefix+"binding_id"] = e.BindingID
			attrs[prefix+"key_name"] = e.KeyName
			attrs[prefix+"value_name"] = e.ValueName
		}
	}

	raw := testSDKv2RawObject(srn, previouslyApplied)

	return &terraform.InstanceState{
		ID:         "test-id",
		Attributes: attrs,
		RawState:   raw,
		RawPlan:    raw,
		RawConfig:  raw,
	}
}

func runSDKv2Diff(t *testing.T, server *fakeAnnotationsServer, wishlist map[string]string, state *terraform.InstanceState) *terraform.InstanceDiff {
	t.Helper()

	m := newTestMeta(t, server, wishlist)

	diff, err := WithDefaultBindings(newTestSDKv2Resource()).Diff(t.Context(), state, terraform.NewResourceConfigRaw(map[string]any{}), m)
	require.NoError(t, err)

	return diff
}

func assertSDKv2Flipped(t *testing.T, diff *terraform.InstanceDiff) {
	t.Helper()

	attrDiff, ok := diff.Attributes[DefaultAnnotationsAppliedAttribute]
	require.True(t, ok, "expected a diff entry for %s", DefaultAnnotationsAppliedAttribute)
	assert.True(t, attrDiff.NewComputed)
}

func assertSDKv2NotFlipped(t *testing.T, diff *terraform.InstanceDiff) {
	t.Helper()

	attrDiff, ok := diff.Attributes[DefaultAnnotationsAppliedAttribute]
	assert.False(t, ok && attrDiff.NewComputed)
}

func TestWithDefaultBindingsSDKv2(t *testing.T) {
	t.Parallel()

	t.Run("returns the resource as-is without a computed srn", func(t *testing.T) {
		t.Parallel()

		r := &schema.Resource{Schema: map[string]*schema.Schema{
			"id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "",
			},
		}}

		assert.Same(t, r, WithDefaultBindings(r))

		r = &schema.Resource{Schema: map[string]*schema.Schema{
			"srn": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "",
			},
		}}

		assert.Same(t, r, WithDefaultBindings(r))
	})

	t.Run("wraps a resource with a computed srn", func(t *testing.T) {
		t.Parallel()

		assert.NotSame(t, newTestSDKv2Resource(), WithDefaultBindings(newTestSDKv2Resource()))
	})

	t.Run("create without default annotations is a no-op", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, nil)
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())
		assert.Empty(t, diags)
		assert.Empty(t, server.created)
		assert.Empty(t, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("create without meta is a no-op", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, "not-a-meta")

		assert.False(t, diags.HasError())
		assert.Empty(t, diags)
		assert.Empty(t, server.created)
	})

	t.Run("create reconciles the default annotations", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())

		assertCreatedBinding(t, server, testValueName("team", "platform"))
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("create reconciles bindings spread over multiple pages", func(t *testing.T) {
		t.Parallel()

		// The stale binding is on the second page: it can only be found (and
		// deleted) if all pages are fetched.
		server := &fakeAnnotationsServer{
			keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")},
			bindings: []*annotationsSDK.Binding{
				testBinding("b-env", "env", "platform"),
				testBinding("b-other", "other", "platform"),
				testBinding("b-stale", "team", "legacy"),
			},
		}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())

		assert.Equal(t, []string{"b-stale"}, server.deleted)

		assertCreatedBinding(t, server, testValueName("team", "platform"))
	})

	t.Run("create warns when a key cannot be resolved", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, map[string]string{"missing": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())
		require.Len(t, diags, 1)
		assert.Equal(t, diag.Warning, diags[0].Severity)
		assert.Contains(t, diags[0].Summary, "Failed to apply default annotations")
		assert.Contains(t, diags[0].Detail, `annotation key "missing" not found`)
		assert.Empty(t, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("create warns when the binding creation fails", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			keys:        []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")},
			createError: http.StatusInternalServerError,
		}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{})

		diags := wrapped.CreateContext(t.Context(), d, m)

		require.False(t, diags.HasError())
		require.Len(t, diags, 1)
		assert.Equal(t, diag.Warning, diags[0].Severity)
		assert.Contains(t, diags[0].Summary, "Failed to apply default annotations")
	})

	t.Run("update reconciles the default annotations", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{"srn": testTargetSrn})

		diags := wrapped.UpdateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())

		assertCreatedBinding(t, server, testValueName("team", "platform"))
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("update deletes the bindings removed from the wishlist", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}
		m := newTestMeta(t, server, nil)
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := newTestSDKv2Resource().Data(testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		diags := wrapped.UpdateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())

		assert.Equal(t, []string{"b-team"}, server.deleted)
		assert.Empty(t, server.created)
		assert.Equal(t, 0, server.bindingsListCalls)
		assert.Empty(t, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("update keeps the previously applied bindings when the reconcile fails", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			keys:        []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")},
			createError: http.StatusInternalServerError,
		}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := newTestSDKv2Resource().Data(testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		diags := wrapped.UpdateContext(t.Context(), d, m)

		require.False(t, diags.HasError())
		require.Len(t, diags, 1)
		assert.Equal(t, diag.Warning, diags[0].Severity)
		assert.Equal(t, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}, rawToAppliedAnnotations(d.Get(DefaultAnnotationsAppliedAttribute)))
	})

	t.Run("update without default annotations is a no-op", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, nil)
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := schema.TestResourceDataRaw(t, newTestSDKv2Resource().Schema, map[string]any{"srn": testTargetSrn})

		diags := wrapped.UpdateContext(t.Context(), d, m)

		assert.False(t, diags.HasError())
		assert.Empty(t, diags)
		assert.Empty(t, server.created)
	})

	t.Run("delete removes the applied bindings recorded in the state", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{
				testBinding("b-team", "team", "platform"),
				testBinding("b-user", "user-key", "platform"),
			},
		}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := newTestSDKv2Resource().Data(testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		diags := wrapped.DeleteContext(t.Context(), d, m)

		assert.False(t, diags.HasError())

		// Only the applied binding is removed, the user binding is left
		// untouched and no listing is needed.
		assert.Equal(t, []string{"b-team"}, server.deleted)
		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("delete warns when a binding deletion fails", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindingsDeleteError: http.StatusInternalServerError,
		}
		m := newTestMeta(t, server, nil)
		wrapped := WithDefaultBindings(newTestSDKv2Resource())
		d := newTestSDKv2Resource().Data(testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		diags := wrapped.DeleteContext(t.Context(), d, m)

		require.False(t, diags.HasError())
		require.Len(t, diags, 1)
		assert.Equal(t, diag.Warning, diags[0].Severity)
		assert.Contains(t, diags[0].Summary, "Failed to remove default annotation bindings")
	})
}

func TestSDKv2CustomizeDiffDrift(t *testing.T) {
	t.Parallel()

	t.Run("flips the attribute when the value rotates", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		assertSDKv2Flipped(t, runSDKv2Diff(t, server, map[string]string{"team": "legacy"}, testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})))
	})

	t.Run("flips the attribute when an applied binding is deleted externally", func(t *testing.T) {
		t.Parallel()

		// The previously applied bindings and the wishlist match, but the binding is gone.
		server := &fakeAnnotationsServer{}

		assertSDKv2Flipped(t, runSDKv2Diff(t, server, map[string]string{"team": "platform"}, testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})))
	})

	t.Run("flips the attribute when the wishlist is emptied", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		assertSDKv2Flipped(t, runSDKv2Diff(t, server, nil, testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})))
	})

	t.Run("does not flip when the previously applied bindings are up to date", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		assertSDKv2NotFlipped(t, runSDKv2Diff(t, server, map[string]string{"team": "platform"}, testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})))
	})

	t.Run("does not flip on create", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		_, err := WithDefaultBindings(newTestSDKv2Resource()).Diff(t.Context(), nil, terraform.NewResourceConfigRaw(map[string]any{}), m)
		require.NoError(t, err)

		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("does not flip on destroy", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		state := testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})
		state.RawPlan = cty.NullVal(testSDKv2ObjectType)

		diff, err := WithDefaultBindings(newTestSDKv2Resource()).Diff(t.Context(), state, terraform.NewResourceConfigRaw(map[string]any{}), m)
		require.NoError(t, err)

		assertSDKv2NotFlipped(t, diff)
		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("tolerates a bindings listing failure", func(t *testing.T) {
		t.Parallel()

		// The previously applied bindings and the wishlist match: the name check passes and
		// the failing live check is skipped.
		server := &fakeAnnotationsServer{bindingsListError: http.StatusInternalServerError}

		assertSDKv2NotFlipped(t, runSDKv2Diff(t, server, map[string]string{"team": "platform"}, testSDKv2DiffState(testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})))
		assert.Equal(t, 1, server.bindingsListCalls)
	})
}
