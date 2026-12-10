package annotations_defaults

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	testOrganizationID = "11111111-1111-1111-1111-111111111111"
	testTargetSrn      = "scw-fip-abcdef0123456789"
)

func testKeyName(name string) string         { return "key-" + name }
func testValueName(key, value string) string { return "value-" + key + "-" + value }
func testBindingID(key, value string) string { return "binding-" + key + "-" + value }
func testPreviouslyApplied(key, value string) AppliedAnnotation {
	return AppliedAnnotation{BindingID: testBindingID(key, value), KeyName: key, ValueName: value}
}

func testKey(name string) *annotationsSDK.ListAllKeysAndValuesResponseKey {
	return &annotationsSDK.ListAllKeysAndValuesResponseKey{
		ID:   testKeyName(name),
		Name: name,
		Values: []*annotationsSDK.ListAllKeysAndValuesResponseValue{
			{ID: testValueName(name, "platform"), Name: "platform"},
			{ID: testValueName(name, "legacy"), Name: "legacy"},
		},
	}
}

func testBinding(id, keyName, valueName string) *annotationsSDK.Binding {
	return &annotationsSDK.Binding{
		ID:        id,
		TargetSrn: testTargetSrn,
		Key:       &annotationsSDK.BindingKey{ID: testKeyName(keyName), Name: keyName},
		Value:     &annotationsSDK.BindingValue{ID: testValueName(keyName, valueName), Name: valueName},
	}
}

func testWishlist(key, value string) []DefaultAnnotation {
	return []DefaultAnnotation{{KeyName: key, KeyID: testKeyName(key), ValueName: value, ValueID: testValueName(key, value)}}
}

type fakeBindingManager struct {
	listErr   error
	createErr error
	deleteErr func(bindingID string) error
	bindings  []*annotationsSDK.Binding
	created   []annotationsSDK.CreateBindingRequest
	deleted   []string
	listCalls int
}

func (f *fakeBindingManager) ListBindings(request *annotationsSDK.ListBindingsRequest, options ...scw.RequestOption) (*annotationsSDK.ListBindingsResponse, error) {
	f.listCalls++

	if f.listErr != nil {
		return nil, f.listErr
	}

	filtered := f.bindings
	if request.TargetSrn != nil {
		filtered = nil

		for _, binding := range f.bindings {
			if binding.TargetSrn == *request.TargetSrn {
				filtered = append(filtered, binding)
			}
		}
	}

	return &annotationsSDK.ListBindingsResponse{
		Bindings:   filtered,
		TotalCount: uint64(len(filtered)),
	}, nil
}

func (f *fakeBindingManager) CreateBinding(request *annotationsSDK.CreateBindingRequest, options ...scw.RequestOption) (*annotationsSDK.Binding, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}

	f.created = append(f.created, *request)

	return &annotationsSDK.Binding{ID: "created-binding-id", TargetSrn: request.TargetSrn}, nil
}

func (f *fakeBindingManager) DeleteBinding(request *annotationsSDK.DeleteBindingRequest, options ...scw.RequestOption) error {
	f.deleted = append(f.deleted, request.BindingID)

	if f.deleteErr != nil {
		return f.deleteErr(request.BindingID)
	}

	return nil
}

func (f *fakeBindingManager) createdBindings() []annotationsSDK.CreateBindingRequest {
	return append([]annotationsSDK.CreateBindingRequest(nil), f.created...)
}

func (f *fakeBindingManager) deletedBindings() []string {
	return append([]string(nil), f.deleted...)
}

func testKeysAndValuesResponse(keys ...*annotationsSDK.ListAllKeysAndValuesResponseKey) *annotationsSDK.ListAllKeysAndValuesResponse {
	return &annotationsSDK.ListAllKeysAndValuesResponse{Keys: keys}
}

func TestResolveWishlist(t *testing.T) {
	t.Run("empty wishlist", func(t *testing.T) {
		resolved, err := resolveWishlist(testKeysAndValuesResponse(testKey("team")), nil)

		require.NoError(t, err)
		assert.Empty(t, resolved)
	})

	t.Run("resolves keys and values sorted by key name", func(t *testing.T) {
		resolved, err := resolveWishlist(testKeysAndValuesResponse(testKey("team"), testKey("env")), map[string]string{"env": "platform", "team": "legacy"})

		require.NoError(t, err)
		require.Len(t, resolved, 2)
		assert.Equal(t, []DefaultAnnotation{
			{KeyName: "env", KeyID: testKeyName("env"), ValueName: "platform", ValueID: testValueName("env", "platform")},
			{KeyName: "team", KeyID: testKeyName("team"), ValueName: "legacy", ValueID: testValueName("team", "legacy")},
		}, resolved)
	})

	t.Run("missing key", func(t *testing.T) {
		_, err := resolveWishlist(testKeysAndValuesResponse(testKey("team")), map[string]string{"env": "platform"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), `annotation key "env" not found`)
	})

	t.Run("missing value", func(t *testing.T) {
		_, err := resolveWishlist(testKeysAndValuesResponse(testKey("team")), map[string]string{"team": "production"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), `annotation value "production" for key "team" not found`)
	})

	t.Run("reports all the missing keys and values", func(t *testing.T) {
		_, err := resolveWishlist(testKeysAndValuesResponse(testKey("team")), map[string]string{"env": "platform", "team": "production"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), `annotation key "env" not found`)
		assert.Contains(t, err.Error(), `annotation value "production" for key "team" not found`)
	})
}

func TestListAllBindings(t *testing.T) {
	t.Run("returns all bindings", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-1", "team", "platform"), testBinding("b-2", "env", "platform")}}

		bindings, err := listAllBindings(t.Context(), api, &annotationsSDK.ListBindingsRequest{TargetSrn: &testTargetSrn})

		require.NoError(t, err)
		require.Len(t, bindings, 2)
		assert.Equal(t, "b-1", bindings[0].ID)
		assert.Equal(t, "b-2", bindings[1].ID)
	})

	t.Run("list error", func(t *testing.T) {
		api := &fakeBindingManager{listErr: errors.New("boom")}

		_, err := listAllBindings(t.Context(), api, &annotationsSDK.ListBindingsRequest{})

		require.Error(t, err)
		assert.ErrorIs(t, err, api.listErr)
	})
}

func TestReconcile(t *testing.T) {
	t.Run("no-op without wishlist and previously applied bindings", func(t *testing.T) {
		api := &fakeBindingManager{}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, nil, nil)

		require.NoError(t, err)
		require.NotNil(t, ensured)
		assert.Empty(t, ensured)
		assert.Equal(t, 0, api.listCalls)
		assert.Empty(t, api.createdBindings())
		assert.Empty(t, api.deletedBindings())
	})

	t.Run("requires an srn", func(t *testing.T) {
		api := &fakeBindingManager{}

		ensured, err := reconcile(t.Context(), api, "", testWishlist("team", "platform"), nil)

		require.Error(t, err)
		assert.Nil(t, ensured)
	})

	t.Run("creates missing bindings", func(t *testing.T) {
		api := &fakeBindingManager{}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, ensured)

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testTargetSrn, created[0].TargetSrn)
		assert.Equal(t, testValueName("team", "platform"), created[0].ValueID)
		assert.Empty(t, api.deletedBindings())
	})

	t.Run("keeps and re-records an already applied binding", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-ok", "team", "platform")}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "platform")})

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "b-ok", KeyName: "team", ValueName: "platform"}}, ensured)
		assert.Empty(t, api.createdBindings())
		assert.Empty(t, api.deletedBindings())
	})

	t.Run("deletes stale bindings and recreates them", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-stale", "team", "legacy")}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "legacy")})

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, ensured)
		assert.Equal(t, []string{"b-stale"}, api.deletedBindings())

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testValueName("team", "platform"), created[0].ValueID)
	})

	t.Run("deletes an applied binding removed from the wishlist", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-removed", "team", "legacy")}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("env", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "legacy")})

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "env", ValueName: "platform"}}, ensured)
		assert.Equal(t, []string{"b-removed"}, api.deletedBindings())

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testValueName("env", "platform"), created[0].ValueID)
	})

	t.Run("deletes all applied bindings when the wishlist is emptied", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{
			testBinding("b-team", "team", "platform"),
			testBinding("b-env", "env", "platform"),
		}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, nil, []AppliedAnnotation{testPreviouslyApplied("team", "platform"), testPreviouslyApplied("env", "platform")})

		require.NoError(t, err)
		require.NotNil(t, ensured)
		assert.Empty(t, ensured)
		assert.Equal(t, []string{"b-team", "b-env"}, api.deletedBindings())
		assert.Empty(t, api.createdBindings())
		assert.Equal(t, 0, api.listCalls)
	})

	t.Run("leaves user bindings untouched when the wishlist is emptied", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{
			testBinding("b-team", "team", "platform"),
			testBinding("b-user", "user-key", "platform"),
		}}

		_, err := reconcile(t.Context(), api, testTargetSrn, nil, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})

		require.NoError(t, err)
		assert.Equal(t, []string{"b-team"}, api.deletedBindings())
	})

	t.Run("recreates a binding deleted externally", func(t *testing.T) {
		// The previously applied bindings record b-ok, but it no longer exists:
		// the binding is created again and the record is refreshed with the new ID.
		api := &fakeBindingManager{}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "platform")})

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, ensured)

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testValueName("team", "platform"), created[0].ValueID)
	})

	t.Run("does not recreate the expected binding when a stale duplicate is deleted", func(t *testing.T) {
		// The expected binding is listed before the stale duplicate: deleting
		// the duplicate must not make the expected binding look missing.
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{
			testBinding("b-ok", "team", "platform"),
			testBinding("b-stale", "team", "legacy"),
		}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "b-ok", KeyName: "team", ValueName: "platform"}}, ensured)
		assert.Equal(t, []string{"b-stale"}, api.deletedBindings())
		assert.Empty(t, api.createdBindings())
	})

	t.Run("ignores 404 on delete", func(t *testing.T) {
		api := &fakeBindingManager{
			bindings: []*annotationsSDK.Binding{testBinding("b-stale", "team", "legacy")},
			deleteErr: func(bindingID string) error {
				return &scw.ResponseError{Message: "not found", StatusCode: http.StatusNotFound}
			},
		}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "legacy")})

		require.NoError(t, err)
		require.Len(t, ensured, 1)

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testValueName("team", "platform"), created[0].ValueID)
	})

	t.Run("keeps no previously applied bindings when a delete fails", func(t *testing.T) {
		api := &fakeBindingManager{
			bindings: []*annotationsSDK.Binding{testBinding("b-stale", "team", "legacy")},
			deleteErr: func(bindingID string) error {
				return &scw.ResponseError{Message: "internal error", StatusCode: http.StatusInternalServerError}
			},
		}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), []AppliedAnnotation{testPreviouslyApplied("team", "legacy")})

		require.Error(t, err)
		assert.Nil(t, ensured)
		assert.Contains(t, err.Error(), "deleting stale binding")
	})

	t.Run("keeps no previously applied bindings when the listing fails", func(t *testing.T) {
		api := &fakeBindingManager{listErr: errors.New("boom")}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.Error(t, err)
		assert.Nil(t, ensured)
		assert.Contains(t, err.Error(), "listing bindings")
	})

	t.Run("keeps no previously applied bindings when the creation fails", func(t *testing.T) {
		api := &fakeBindingManager{createErr: errors.New("boom")}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.Error(t, err)
		assert.Nil(t, ensured)
		assert.ErrorIs(t, err, api.createErr)
	})

	t.Run("ignores bindings under other keys", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-other", "env", "platform")}}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.NoError(t, err)
		require.Len(t, ensured, 1)
		assert.Empty(t, api.deletedBindings())

		created := api.createdBindings()
		require.Len(t, created, 1)
		assert.Equal(t, testValueName("team", "platform"), created[0].ValueID)
	})

	t.Run("is idempotent on a retry", func(t *testing.T) {
		// A first run fails on creation: the caller keeps the previously applied bindings
		// and the second run must not duplicate the bindings it created.
		api := &fakeBindingManager{createErr: errors.New("boom")}

		_, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)
		require.Error(t, err)

		// The first create failed, but a second attempt for the same item
		// succeeded in the meantime (for example from another apply): the
		// binding now exists and must be kept, not duplicated.
		api.createErr = nil
		api.bindings = []*annotationsSDK.Binding{testBinding("b-ok", "team", "platform")}

		ensured, err := reconcile(t.Context(), api, testTargetSrn, testWishlist("team", "platform"), nil)

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "b-ok", KeyName: "team", ValueName: "platform"}}, ensured)
		assert.Empty(t, api.createdBindings())
	})
}

func TestDeleteAppliedBindings(t *testing.T) {
	t.Run("no-op without previously applied bindings", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{testBinding("b-1", "team", "platform")}}

		require.NoError(t, deleteAppliedBindings(t.Context(), api, testTargetSrn, nil))

		assert.Empty(t, api.deletedBindings())
		assert.Equal(t, 0, api.listCalls)
	})

	t.Run("deletes the given bindings by ID", func(t *testing.T) {
		api := &fakeBindingManager{bindings: []*annotationsSDK.Binding{
			testBinding("b-team", "team", "platform"),
			testBinding("b-env", "env", "platform"),
		}}

		require.NoError(t, deleteAppliedBindings(t.Context(), api, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		assert.Equal(t, []string{"b-team"}, api.deletedBindings())
		assert.Equal(t, 0, api.listCalls)
	})

	t.Run("ignores 404", func(t *testing.T) {
		api := &fakeBindingManager{
			deleteErr: func(bindingID string) error {
				return &scw.ResponseError{Message: "not found", StatusCode: http.StatusNotFound}
			},
		}

		require.NoError(t, deleteAppliedBindings(t.Context(), api, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))
	})

	t.Run("propagates non-404 error", func(t *testing.T) {
		api := &fakeBindingManager{
			deleteErr: func(bindingID string) error {
				return &scw.ResponseError{Message: "internal error", StatusCode: http.StatusInternalServerError}
			},
		}

		err := deleteAppliedBindings(t.Context(), api, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "deleting binding")
	})
}

func TestDriftDetected(t *testing.T) {
	t.Run("no drift without previously applied bindings and wishlist", func(t *testing.T) {
		assert.False(t, DriftDetected(nil, nil, nil, false))
	})

	t.Run("drift when the wishlist is not applied yet", func(t *testing.T) {
		assert.True(t, DriftDetected(nil, map[string]string{"team": "platform"}, nil, false))
	})

	t.Run("drift when the wishlist is emptied", func(t *testing.T) {
		assert.True(t, DriftDetected([]AppliedAnnotation{testPreviouslyApplied("team", "platform")}, nil, nil, false))
	})

	t.Run("no drift when the previously applied bindings match the wishlist", func(t *testing.T) {
		assert.False(t, DriftDetected([]AppliedAnnotation{testPreviouslyApplied("team", "platform")}, map[string]string{"team": "platform"}, nil, false))
	})

	t.Run("drift when a key is removed from the wishlist", func(t *testing.T) {
		assert.True(t, DriftDetected([]AppliedAnnotation{testPreviouslyApplied("team", "platform"), testPreviouslyApplied("env", "platform")}, map[string]string{"team": "platform"}, nil, false))
	})

	t.Run("drift when a key is added to the wishlist", func(t *testing.T) {
		assert.True(t, DriftDetected([]AppliedAnnotation{testPreviouslyApplied("team", "platform")}, map[string]string{"team": "platform", "env": "platform"}, nil, false))
	})

	t.Run("drift when the value rotates", func(t *testing.T) {
		assert.True(t, DriftDetected([]AppliedAnnotation{testPreviouslyApplied("team", "legacy")}, map[string]string{"team": "platform"}, nil, false))
	})

	t.Run("drift when an applied binding is deleted externally", func(t *testing.T) {
		previouslyApplied := []AppliedAnnotation{testPreviouslyApplied("team", "platform")}

		assert.True(t, DriftDetected(previouslyApplied, map[string]string{"team": "platform"}, []*annotationsSDK.Binding{testBinding("b-other", "env", "platform")}, true))
	})

	t.Run("no drift when all applied bindings are alive", func(t *testing.T) {
		previouslyApplied := []AppliedAnnotation{testPreviouslyApplied("team", "platform")}

		assert.False(t, DriftDetected(previouslyApplied, map[string]string{"team": "platform"}, []*annotationsSDK.Binding{
			testBinding(testBindingID("team", "platform"), "team", "platform"),
			testBinding("b-user", "user-key", "platform"),
		}, true))
	})

	t.Run("drift when the live bindings are listed but all applied bindings are gone", func(t *testing.T) {
		previouslyApplied := []AppliedAnnotation{testPreviouslyApplied("team", "platform")}

		assert.True(t, DriftDetected(previouslyApplied, map[string]string{"team": "platform"}, []*annotationsSDK.Binding{}, true))
	})

	t.Run("the live check is skipped when the bindings could not be listed", func(t *testing.T) {
		previouslyApplied := []AppliedAnnotation{testPreviouslyApplied("team", "platform")}

		assert.False(t, DriftDetected(previouslyApplied, map[string]string{"team": "platform"}, nil, false))
	})
}

func TestReconcileDefaultBindingsForSrn(t *testing.T) {
	t.Run("no-op without a meta", func(t *testing.T) {
		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), nil, testTargetSrn, nil)

		require.NoError(t, err)
		assert.Nil(t, ensured)
	})

	t.Run("no-op without default annotations and previously applied bindings", func(t *testing.T) {
		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, nil)

		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)

		require.NoError(t, err)
		require.NotNil(t, ensured)
		assert.Empty(t, ensured)
		assert.Empty(t, server.created)
		assert.Equal(t, 0, server.listCalls)
	})

	t.Run("deletes the applied bindings when the default annotations are unset", func(t *testing.T) {
		server := &fakeAnnotationsServer{bindings: []*annotationsSDK.Binding{
			testBinding(testBindingID("team", "platform"), "team", "platform"),
			testBinding(testBindingID("env", "platform"), "env", "platform"),
		}}
		m := newTestMeta(t, server, nil)

		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform"), testPreviouslyApplied("env", "platform")})

		require.NoError(t, err)
		require.NotNil(t, ensured)
		assert.Empty(t, ensured)
		assert.Equal(t, []string{testBindingID("team", "platform"), testBindingID("env", "platform")}, server.deleted)
		// No keys and values listing is needed to delete the previously applied bindings.
		assert.Equal(t, 0, server.listCalls)
	})

	t.Run("reconciles the default annotations", func(t *testing.T) {
		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)

		require.NoError(t, err)
		assert.Equal(t, []AppliedAnnotation{{BindingID: "created-binding-id", KeyName: "team", ValueName: "platform"}}, ensured)
		assertCreatedBinding(t, server, testValueName("team", "platform"))
	})

	t.Run("caches the organization keys and values listing", func(t *testing.T) {
		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		_, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)
		require.NoError(t, err)

		_, err = ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)
		require.NoError(t, err)

		assert.Equal(t, 1, server.listCalls)
		assert.Len(t, server.created, 2)
	})

	t.Run("invalidating the cache triggers a new listing", func(t *testing.T) {
		server := &fakeAnnotationsServer{keys: []*annotationsSDK.ListAllKeysAndValuesResponseKey{testKey("team")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		_, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)
		require.NoError(t, err)
		require.Equal(t, 1, server.listCalls)

		m.InvalidateAnnotationCache()

		_, err = ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)
		require.NoError(t, err)

		assert.Equal(t, 2, server.listCalls)
	})

	t.Run("returns a resolution error when a key cannot be resolved", func(t *testing.T) {
		server := &fakeAnnotationsServer{}
		m := newTestMeta(t, server, map[string]string{"missing": "platform"})

		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)

		require.Error(t, err)
		assert.Nil(t, ensured)
		assert.Contains(t, err.Error(), `annotation key "missing" not found`)
	})

	t.Run("returns a resolution error when the keys and values listing fails", func(t *testing.T) {
		server := &fakeAnnotationsServer{listError: http.StatusInternalServerError}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		ensured, err := ReconcileDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil)

		require.Error(t, err)
		assert.Nil(t, ensured)
		assert.Contains(t, err.Error(), "listing annotation keys and values")
	})
}

func TestDeleteDefaultBindingsForSrn(t *testing.T) {
	t.Run("no-op without a meta", func(t *testing.T) {
		require.NoError(t, DeleteDefaultBindingsForSrn(t.Context(), nil, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))
	})

	t.Run("no-op without previously applied bindings", func(t *testing.T) {
		server := &fakeAnnotationsServer{bindings: []*annotationsSDK.Binding{testBinding("b-team", "team", "platform")}}
		m := newTestMeta(t, server, map[string]string{"team": "platform"})

		require.NoError(t, DeleteDefaultBindingsForSrn(t.Context(), m, testTargetSrn, nil))

		assert.Empty(t, server.deleted)
	})

	t.Run("deletes only the applied bindings", func(t *testing.T) {
		server := &fakeAnnotationsServer{bindings: []*annotationsSDK.Binding{
			testBinding(testBindingID("team", "platform"), "team", "platform"),
			testBinding("b-user", "user-key", "platform"),
		}}
		m := newTestMeta(t, server, nil)

		require.NoError(t, DeleteDefaultBindingsForSrn(t.Context(), m, testTargetSrn, []AppliedAnnotation{testPreviouslyApplied("team", "platform")}))

		assert.Equal(t, []string{testBindingID("team", "platform")}, server.deleted)
	})
}

// fakeAnnotationsServer serves the annotations API endpoints with the given
// keys and initial bindings. It records the create and delete binding calls.
type fakeAnnotationsServer struct {
	keys                []*annotationsSDK.ListAllKeysAndValuesResponseKey
	bindings            []*annotationsSDK.Binding
	created             []annotationsSDK.CreateBindingRequest
	deleted             []string
	createError         int
	listError           int
	listCalls           int
	bindingsListError   int
	bindingsListCalls   int
	bindingsDeleteError int
}

func (s *fakeAnnotationsServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/annotations/v1/all-keys-and-values":
		s.listCalls++

		if s.listError != 0 {
			http.Error(w, "internal error", s.listError)

			return
		}

		writeTestJSON(w, &annotationsSDK.ListAllKeysAndValuesResponse{Keys: s.keys})
	case r.Method == http.MethodGet && r.URL.Path == "/annotations/v1/bindings":
		s.serveListBindings(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/annotations/v1/bindings":
		var req annotationsSDK.CreateBindingRequest

		_ = json.NewDecoder(r.Body).Decode(&req)

		s.created = append(s.created, req)

		if s.createError != 0 {
			http.Error(w, "internal error", s.createError)

			return
		}

		writeTestJSON(w, &annotationsSDK.Binding{ID: "created-binding-id", TargetSrn: req.TargetSrn})
	case r.Method == http.MethodDelete && len(r.URL.Path) > len("/annotations/v1/bindings/"):
		s.deleted = append(s.deleted, r.URL.Path[len("/annotations/v1/bindings/"):])

		if s.bindingsDeleteError != 0 {
			http.Error(w, "internal error", s.bindingsDeleteError)

			return
		}

		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (s *fakeAnnotationsServer) serveListBindings(w http.ResponseWriter, r *http.Request) {
	s.bindingsListCalls++

	if s.bindingsListError != 0 {
		http.Error(w, "internal error", s.bindingsListError)

		return
	}

	const pageSize = 2

	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}

	start := min((page-1)*pageSize, len(s.bindings))

	writeTestJSON(w, &annotationsSDK.ListBindingsResponse{Bindings: s.bindings[start:min(start+pageSize, len(s.bindings))], TotalCount: uint64(len(s.bindings))})
}

func writeTestJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(v); err != nil {
		return
	}
}

func assertCreatedBinding(t *testing.T, server *fakeAnnotationsServer, valueID string) {
	t.Helper()

	require.Len(t, server.created, 1)
	assert.Equal(t, testTargetSrn, server.created[0].TargetSrn)
	assert.Equal(t, valueID, server.created[0].ValueID)
}

func newTestMeta(t *testing.T, server *fakeAnnotationsServer, wishlist map[string]string) *meta.Meta {
	t.Helper()

	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	profile := &scw.Profile{
		APIURL:                &httpServer.URL,
		AccessKey:             new("SCWTESTACCESSKEY0000"),
		SecretKey:             new("22222222-2222-2222-2222-222222222222"),
		DefaultOrganizationID: &testOrganizationID,
	}

	m, err := meta.NewMetaFromProfile(t.Context(), profile, &meta.CredentialsSource{}, nil, nil, "test", &http.Client{Transport: http.DefaultTransport}, wishlist)
	require.NoError(t, err)

	return m
}
