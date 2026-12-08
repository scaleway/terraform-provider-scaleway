package annotations_defaults

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	frameworkSchema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testAppliedBindingType = tftypes.Object{
	AttributeTypes: map[string]tftypes.Type{
		"binding_id": tftypes.String,
		"key_name":   tftypes.String,
		"value_name": tftypes.String,
	},
}

var testAppliedAttrType = tftypes.List{ElementType: testAppliedBindingType}

var testFrameworkResourceType = tftypes.Object{
	AttributeTypes: map[string]tftypes.Type{
		"id":                               tftypes.String,
		"srn":                              tftypes.String,
		DefaultAnnotationsAppliedAttribute: testAppliedAttrType,
	},
}

var testFrameworkSchema = frameworkSchema.Schema{
	Attributes: map[string]frameworkSchema.Attribute{
		"id":                               frameworkSchema.StringAttribute{Computed: true},
		"srn":                              frameworkSchema.StringAttribute{Computed: true},
		DefaultAnnotationsAppliedAttribute: DefaultAnnotationsAppliedAttributeFw(),
	},
}

// minimal mock Framework resource with a Computed "srn" attribute
type testFrameworkResource struct {
	stateAttrs   map[string]tftypes.Value
	deleteCalled bool
}

func (r *testFrameworkResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "scaleway_test"
}

func (r *testFrameworkResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = testFrameworkSchema
}

func (r *testFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.writeState(&resp.State)
}

func (r *testFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
}

func (r *testFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.writeState(&resp.State)
}

func (r *testFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.deleteCalled = true
}

func (r *testFrameworkResource) writeState(state *tfsdk.State) {
	if r.stateAttrs != nil {
		state.Raw = tftypes.NewValue(testFrameworkResourceType, r.stateAttrs)
	}
}

type testIdentityFrameworkResource struct {
	testFrameworkResource
}

func (r *testIdentityFrameworkResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{},
		},
		Version: 0,
	}
}

// testAppliedValue returns the tftypes value of the
// default_annotations_applied attribute for the given entries (null when
// empty).
func testAppliedValue(entries []AppliedAnnotation) tftypes.Value {
	if len(entries) == 0 {
		return tftypes.NewValue(testAppliedAttrType, nil)
	}

	values := make([]tftypes.Value, len(entries))
	for i, entry := range entries {
		values[i] = tftypes.NewValue(testAppliedBindingType, map[string]tftypes.Value{
			"binding_id": tftypes.NewValue(tftypes.String, entry.BindingID),
			"key_name":   tftypes.NewValue(tftypes.String, entry.KeyName),
			"value_name": tftypes.NewValue(tftypes.String, entry.ValueName),
		})
	}

	return tftypes.NewValue(testAppliedAttrType, values)
}

func testFrameworkStateAttrs(id, srn string, previouslyApplied []AppliedAnnotation) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"id":                               tftypes.NewValue(tftypes.String, id),
		"srn":                              tftypes.NewValue(tftypes.String, srn),
		DefaultAnnotationsAppliedAttribute: testAppliedValue(previouslyApplied),
	}
}

func testFrameworkState(id, srn string, previouslyApplied []AppliedAnnotation) tfsdk.State {
	return tfsdk.State{
		Raw:    tftypes.NewValue(testFrameworkResourceType, testFrameworkStateAttrs(id, srn, previouslyApplied)),
		Schema: testFrameworkSchema,
	}
}

func testFrameworkNullState() tfsdk.State {
	return tfsdk.State{
		Raw:    tftypes.NewValue(testFrameworkResourceType, nil),
		Schema: testFrameworkSchema,
	}
}

func testFrameworkPlanAttrs(id, srn string, previouslyApplied []AppliedAnnotation) map[string]tftypes.Value {
	return testFrameworkStateAttrs(id, srn, previouslyApplied)
}

func testFrameworkPlan(id, srn string, previouslyApplied []AppliedAnnotation) tfsdk.Plan {
	return tfsdk.Plan{
		Raw:    tftypes.NewValue(testFrameworkResourceType, testFrameworkPlanAttrs(id, srn, previouslyApplied)),
		Schema: testFrameworkSchema,
	}
}

func testFrameworkNullPlan() tfsdk.Plan {
	return tfsdk.Plan{
		Raw:    tftypes.NewValue(testFrameworkResourceType, nil),
		Schema: testFrameworkSchema,
	}
}

func newTestCreateResponse() resource.CreateResponse {
	return resource.CreateResponse{State: testFrameworkNullState()}
}

func stateApplied(ctx context.Context, t *testing.T, state tfsdk.State) []AppliedAnnotation {
	t.Helper()

	var models []AppliedAnnotationModel

	diags := state.GetAttribute(ctx, path.Root(DefaultAnnotationsAppliedAttribute), &models)
	require.False(t, diags.HasError())

	return modelsToAppliedAnnotations(models)
}

func newConfiguredFrameworkWrapper(t *testing.T, server *fakeAnnotationsServer, wishlist map[string]string, inner resource.Resource) *frameworkDefaultBindingsWrapper {
	t.Helper()

	m := newTestMeta(t, server, wishlist)

	wrapped := WithDefaultBindingsFramework(func() resource.Resource { return inner })()

	w, ok := wrapped.(*frameworkDefaultBindingsWrapper)
	require.True(t, ok)

	var configureResp resource.ConfigureResponse

	w.Configure(t.Context(), resource.ConfigureRequest{ProviderData: m}, &configureResp)
	assert.False(t, configureResp.Diagnostics.HasError())

	return w
}

func TestWithDefaultBindingsFramework(t *testing.T) {
	t.Parallel()

	t.Run("create without default annotations is a no-op", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, nil, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())
		assert.Empty(t, server.created)
		assert.Empty(t, stateApplied(t.Context(), t, createResp.State))
	})

	t.Run("create without meta is a no-op", func(t *testing.T) {
		t.Parallel()

		wrapped := WithDefaultBindingsFramework(func() resource.Resource {
			return &testFrameworkResource{stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil)}
		})()

		w, ok := wrapped.(*frameworkDefaultBindingsWrapper)
		require.True(t, ok)

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())
	})

	t.Run("create reconciles the default annotations", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())
		assertCreatedBinding(t, server, testValueName("team", "platform"))
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, stateApplied(t.Context(), t, createResp.State))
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

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())

		assert.Equal(t, []string{"b-stale"}, server.deleted)
		assertCreatedBinding(t, server, testValueName("team", "platform"))
	})

	t.Run("create warns when a key cannot be resolved", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"missing": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())

		require.Len(t, createResp.Diagnostics, 1)
		assert.Equal(t, diag.SeverityWarning, createResp.Diagnostics[0].Severity())
		assert.Equal(t, "Failed to apply default annotations", createResp.Diagnostics[0].Summary())
		assert.Contains(t, createResp.Diagnostics[0].Detail(), `annotation key "missing" not found`)
	})

	t.Run("create warns when the binding creation fails", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			keys:        []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")},
			createError: http.StatusInternalServerError,
		}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		createResp := newTestCreateResponse()

		w.Create(t.Context(), resource.CreateRequest{}, &createResp)

		assert.False(t, createResp.Diagnostics.HasError())

		require.Len(t, createResp.Diagnostics, 1)
		assert.Equal(t, diag.SeverityWarning, createResp.Diagnostics[0].Severity())
		assert.Equal(t, "Failed to apply default annotations", createResp.Diagnostics[0].Summary())

		// The previously applied bindings are not recorded on failure.
		assert.Empty(t, stateApplied(t.Context(), t, createResp.State))
	})

	t.Run("update reconciles the default annotations", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		updateResp := resource.UpdateResponse{State: testFrameworkNullState()}

		w.Update(t.Context(), resource.UpdateRequest{State: testFrameworkState("id-1", testTargetSrn, nil)}, &updateResp)

		assert.False(t, updateResp.Diagnostics.HasError())
		assertCreatedBinding(t, server, testValueName("team", "platform"))
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, stateApplied(t.Context(), t, updateResp.State))
	})

	t.Run("update deletes the bindings removed from the wishlist", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		// The state still carries the previously applied binding, the
		// default annotations have been unset.
		w := newConfiguredFrameworkWrapper(t, server, nil, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		updateResp := resource.UpdateResponse{State: testFrameworkNullState()}

		w.Update(t.Context(), resource.UpdateRequest{State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})}, &updateResp)

		assert.False(t, updateResp.Diagnostics.HasError())

		assert.Equal(t, []string{"b-team"}, server.deleted)
		assert.Empty(t, server.created)
		assert.Equal(t, 0, server.bindingsListCalls)
		assert.Empty(t, stateApplied(t.Context(), t, updateResp.State))
	})

	t.Run("update keeps the previously applied bindings when the reconcile fails", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			keys:        []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")},
			createError: http.StatusInternalServerError,
		}

		// The binding was deleted externally: the reconcile tries to create
		// it again and fails, so the previously applied bindings must be kept.
		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		})

		updateResp := resource.UpdateResponse{State: testFrameworkNullState()}

		w.Update(t.Context(), resource.UpdateRequest{State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})}, &updateResp)

		assert.False(t, updateResp.Diagnostics.HasError())

		require.Len(t, updateResp.Diagnostics, 1)
		assert.Equal(t, diag.SeverityWarning, updateResp.Diagnostics[0].Severity())
		assert.Equal(t, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}, stateApplied(t.Context(), t, updateResp.State))
	})

	t.Run("update without default annotations is a no-op", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, nil, &testFrameworkResource{
			stateAttrs: testFrameworkStateAttrs("id-1", testTargetSrn, nil),
		})

		updateResp := resource.UpdateResponse{State: testFrameworkNullState()}

		w.Update(t.Context(), resource.UpdateRequest{State: testFrameworkState("id-1", testTargetSrn, nil)}, &updateResp)

		assert.False(t, updateResp.Diagnostics.HasError())
		assert.Empty(t, server.created)
		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("delete removes the applied bindings recorded in the state", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{
				testBinding("b-team", "team", "platform"),
				testBinding("b-user", "user-key", "platform"),
			},
		}

		inner := &testFrameworkResource{}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, inner)

		var deleteResp resource.DeleteResponse

		w.Delete(t.Context(), resource.DeleteRequest{State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})}, &deleteResp)

		assert.False(t, deleteResp.Diagnostics.HasError())
		assert.True(t, inner.deleteCalled)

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

		w := newConfiguredFrameworkWrapper(t, server, nil, &testFrameworkResource{})

		var deleteResp resource.DeleteResponse

		w.Delete(t.Context(), resource.DeleteRequest{State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})}, &deleteResp)

		assert.False(t, deleteResp.Diagnostics.HasError())

		require.Len(t, deleteResp.Diagnostics, 1)
		assert.Equal(t, diag.SeverityWarning, deleteResp.Diagnostics[0].Severity())
		assert.Equal(t, "Failed to remove default annotation bindings", deleteResp.Diagnostics[0].Summary())
	})

	t.Run("import fails cleanly when the inner resource does not support import", func(t *testing.T) {
		t.Parallel()

		wrapped := WithDefaultBindingsFramework(func() resource.Resource { return &testFrameworkResource{} })()

		w, ok := wrapped.(*frameworkDefaultBindingsWrapper)
		require.True(t, ok)

		var importResp resource.ImportStateResponse

		w.ImportState(t.Context(), resource.ImportStateRequest{ID: "id-1"}, &importResp)

		require.True(t, importResp.Diagnostics.HasError())
		assert.Equal(t, "Resource Import Not Implemented", importResp.Diagnostics[0].Summary())
	})

	t.Run("identity resources are wrapped with identity support", func(t *testing.T) {
		t.Parallel()

		wrapped := WithDefaultBindingsFramework(func() resource.Resource { return &testIdentityFrameworkResource{} })()

		w, ok := wrapped.(*frameworkDefaultBindingsIdentityWrapper)
		require.True(t, ok)

		require.Implements(t, (*resource.ResourceWithIdentity)(nil), w)

		var identityResp resource.IdentitySchemaResponse

		w.IdentitySchema(t.Context(), resource.IdentitySchemaRequest{}, &identityResp)

		assert.False(t, identityResp.Diagnostics.HasError())
		assert.Contains(t, identityResp.IdentitySchema.Attributes, "id")
	})
}

func planApplied(ctx context.Context, t *testing.T, plan tfsdk.Plan) types.List {
	t.Helper()

	var applied types.List

	diags := plan.GetAttribute(ctx, path.Root(DefaultAnnotationsAppliedAttribute), &applied)
	require.False(t, diags.HasError())

	return applied
}

func TestFrameworkModifyPlanDrift(t *testing.T) {
	t.Parallel()

	t.Run("flips the attribute when the value rotates", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "legacy"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
	})

	t.Run("flips the attribute when an applied binding is deleted externally", func(t *testing.T) {
		t.Parallel()

		// The previously applied bindings and the wishlist match, but the binding is gone.
		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
	})

	t.Run("flips the attribute when the wishlist is emptied", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		w := newConfiguredFrameworkWrapper(t, server, nil, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
	})

	t.Run("does not flip when the previously applied bindings are up to date", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{
			bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")},
		}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.False(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
	})

	t.Run("does not flip on create", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkNullState(),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, nil),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.False(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("does not flip on destroy", func(t *testing.T) {
		t.Parallel()

		server := &fakeAnnotationsServer{}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkNullPlan(),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.Equal(t, 0, server.bindingsListCalls)
	})

	t.Run("tolerates a bindings listing failure", func(t *testing.T) {
		t.Parallel()

		// The previously applied bindings and the wishlist match: the name check passes and
		// the failing live check is skipped.
		server := &fakeAnnotationsServer{bindingsListError: http.StatusInternalServerError}

		w := newConfiguredFrameworkWrapper(t, server, map[string]string{"team": "platform"}, &testFrameworkResource{})

		req := resource.ModifyPlanRequest{
			State: testFrameworkState("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
			Plan:  testFrameworkPlan("id-1", testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}),
		}

		var resp resource.ModifyPlanResponse

		resp.Plan = req.Plan

		w.ModifyPlan(t.Context(), req, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.False(t, planApplied(t.Context(), t, resp.Plan).IsUnknown())
		assert.Equal(t, 1, server.bindingsListCalls)
	})
}
