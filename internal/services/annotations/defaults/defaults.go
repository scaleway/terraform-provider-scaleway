package annotations_defaults

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"

	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
)

type DefaultAnnotation struct {
	KeyName   string
	KeyID     string
	ValueName string
	ValueID   string
}

// AppliedAnnotation is a single binding created by the provider from the
// default_annotations configuration, as recorded in the resource state
// default_annotations_applied attribute.
type AppliedAnnotation struct {
	BindingID string
	KeyName   string
	ValueName string
}

type bindingManager interface {
	ListBindings(request *annotationsSDK.ListBindingsRequest, options ...scw.RequestOption) (*annotationsSDK.ListBindingsResponse, error)
	CreateBinding(request *annotationsSDK.CreateBindingRequest, options ...scw.RequestOption) (*annotationsSDK.Binding, error)
	DeleteBinding(request *annotationsSDK.DeleteBindingRequest, options ...scw.RequestOption) error
}

// resolveWishlist resolves the default annotations of the provider
// configuration (key name/value name) to their API IDs using the given
// listing of the organization keys and values. Keys and values must be
// created by the user (via Terraform or any other means). All the missing
// keys and values are reported in a single error.
// TODO: (iteration 3) this function should also reconcile default_annotations with the annotations
// set in the resource config itself, with priority for the resource config annotations.
func resolveWishlist(all *annotationsSDK.ListAllKeysAndValuesResponse, defaultAnnotations map[string]string) ([]DefaultAnnotation, error) {
	if len(defaultAnnotations) == 0 {
		return nil, nil
	}

	keyIDs := make(map[string]string, len(all.Keys))

	valueIDs := make(map[string]map[string]string, len(all.Keys))
	for _, key := range all.Keys {
		keyIDs[key.Name] = key.ID

		values := make(map[string]string, len(key.Values))
		for _, value := range key.Values {
			values[value.Name] = value.ID
		}

		valueIDs[key.Name] = values
	}

	names := make([]string, 0, len(defaultAnnotations))
	for name := range defaultAnnotations {
		names = append(names, name)
	}

	sort.Strings(names)

	var missing []string

	wishlist := make([]DefaultAnnotation, 0, len(names))
	for _, keyName := range names {
		valueName := defaultAnnotations[keyName]

		keyID, keyFound := keyIDs[keyName]
		if !keyFound {
			missing = append(missing, missingKeyError(keyName))

			continue
		}

		valueID, valueFound := valueIDs[keyName][valueName]
		if !valueFound {
			missing = append(missing, missingValueError(keyName, valueName))

			continue
		}

		wishlist = append(wishlist, DefaultAnnotation{
			KeyName:   keyName,
			KeyID:     keyID,
			ValueName: valueName,
			ValueID:   valueID,
		})
	}

	if len(missing) > 0 {
		return nil, errors.New(strings.Join(missing, "; "))
	}

	return wishlist, nil
}

func missingKeyError(keyName string) string {
	return fmt.Sprintf(
		"annotation key %q not found, create it beforehand (for example with the scaleway_annotations_key resource)",
		keyName,
	)
}

func missingValueError(keyName, valueName string) string {
	return fmt.Sprintf(
		"annotation value %q for key %q not found, create it beforehand (for example with the scaleway_annotations_value resource)",
		valueName,
		keyName,
	)
}

func listAllBindings(ctx context.Context, api bindingManager, req *annotationsSDK.ListBindingsRequest) ([]*annotationsSDK.Binding, error) {
	resp, err := api.ListBindings(req, scw.WithContext(ctx), scw.WithAllPages())
	if err != nil {
		return nil, err
	}

	return resp.Bindings, nil
}

// listBindingsForSrn lists all the bindings of the resource identified by srn
// in the AnnotationsAPI. listed is false when the listing failed, in which
// case the caller should skip the live binding checks.
func listBindingsForSrn(ctx context.Context, api bindingManager, srn string) ([]*annotationsSDK.Binding, bool) {
	bindings, err := listAllBindings(ctx, api, &annotationsSDK.ListBindingsRequest{TargetSrn: &srn})
	if err != nil {
		return nil, false
	}

	return bindings, true
}

// reconcile ensures the resource identified by srn carries a binding for each
// resolved default annotation and removes the previously applied bindings
// that are no longer part of the wishlist.
// The applied bindings that exist after the operation are returned.
// The operation is idempotent.
func reconcile(ctx context.Context, api bindingManager, srn string, wishlist []DefaultAnnotation, previouslyApplied []AppliedAnnotation) ([]AppliedAnnotation, error) {
	if srn == "" {
		return nil, errors.New("reconcile requires an srn")
	}

	if len(wishlist) == 0 {
		if len(previouslyApplied) == 0 {
			return []AppliedAnnotation{}, nil
		}

		if err := deleteAppliedBindings(ctx, api, srn, previouslyApplied); err != nil {
			return nil, err
		}

		return []AppliedAnnotation{}, nil
	}

	bindings, err := listAllBindings(ctx, api, &annotationsSDK.ListBindingsRequest{TargetSrn: &srn})
	if err != nil {
		return nil, fmt.Errorf("listing bindings for %q: %w", srn, err)
	}

	bindingsByKeyID := make(map[string][]*annotationsSDK.Binding)

	for _, binding := range bindings {
		if binding.Key == nil || binding.Value == nil {
			continue
		}

		bindingsByKeyID[binding.Key.ID] = append(bindingsByKeyID[binding.Key.ID], binding)
	}

	// Remove the previously applied bindings that are no longer part of the
	// wishlist. Bindings still in the wishlist are handled below: their live
	// counterpart is kept and re-recorded in the returned list.
	for _, applied := range previouslyApplied {
		if _, stillWanted := findWishlistItem(wishlist, applied.KeyName, applied.ValueName); stillWanted {
			continue
		}

		if err := deleteBinding(ctx, api, srn, applied.BindingID); err != nil {
			return nil, err
		}
	}

	ensured := make([]AppliedAnnotation, 0, len(wishlist))

	for _, item := range wishlist {
		existingBinding := ""

		for _, binding := range bindingsByKeyID[item.KeyID] {
			if binding.Value.ID == item.ValueID {
				existingBinding = binding.ID

				continue
			}

			if err := deleteBinding(ctx, api, srn, binding.ID); err != nil {
				return nil, err
			}
		}

		if existingBinding != "" {
			ensured = append(ensured, AppliedAnnotation{
				BindingID: existingBinding,
				KeyName:   item.KeyName,
				ValueName: item.ValueName,
			})

			continue
		}

		newBinding, err := api.CreateBinding(&annotationsSDK.CreateBindingRequest{
			TargetSrn: srn,
			ValueID:   item.ValueID,
		}, scw.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("creating binding for annotation %q=%q on %q: %w", item.KeyName, item.ValueName, srn, err)
		}

		ensured = append(ensured, AppliedAnnotation{
			BindingID: newBinding.ID,
			KeyName:   item.KeyName,
			ValueName: item.ValueName,
		})
	}

	return ensured, nil
}

func findWishlistItem(wishlist []DefaultAnnotation, keyName, valueName string) (*DefaultAnnotation, bool) {
	for i := range wishlist {
		if wishlist[i].KeyName == keyName && wishlist[i].ValueName == valueName {
			return &wishlist[i], true
		}
	}

	return nil, false
}

func deleteBinding(ctx context.Context, api bindingManager, srn, bindingID string) error {
	err := api.DeleteBinding(&annotationsSDK.DeleteBindingRequest{BindingID: bindingID}, scw.WithContext(ctx))
	if err != nil && !httperrors.Is404(err) {
		return fmt.Errorf("deleting binding %q on %q: %w", bindingID, srn, err)
	}

	return nil
}

func deleteAppliedBindings(ctx context.Context, api bindingManager, srn string, previouslyApplied []AppliedAnnotation) error {
	for _, applied := range previouslyApplied {
		if err := deleteBinding(ctx, api, srn, applied.BindingID); err != nil {
			return err
		}
	}

	return nil
}

// ReconcileDefaultBindingsForSrn resolves the default annotations from the
// provider configuration and reconciles the bindings of the resource
// identified by srn against the previously applied bindings (the content of the
// resource default_annotations_applied attribute).
func ReconcileDefaultBindingsForSrn(ctx context.Context, m *meta.Meta, srn string, previouslyApplied []AppliedAnnotation) ([]AppliedAnnotation, error) {
	if m == nil {
		return nil, nil
	}

	if srn == "" {
		if len(previouslyApplied) == 0 {
			return []AppliedAnnotation{}, nil
		}

		return nil, errors.New(
			"reconciling default annotations requires an srn, got previously applied bindings without an srn",
		)
	}

	if len(m.DefaultAnnotations()) == 0 && len(previouslyApplied) == 0 {
		return []AppliedAnnotation{}, nil
	}

	api := annotationsSDK.NewAPI(m.ScwClient())

	var wishlist []DefaultAnnotation

	if len(m.DefaultAnnotations()) > 0 {
		all, err := m.ListAllAnnotationKeysAndValues(ctx)
		if err != nil {
			return nil, err
		}

		wishlist, err = resolveWishlist(all, m.DefaultAnnotations())
		if err != nil {
			return nil, err
		}
	}

	return reconcile(ctx, api, srn, wishlist, previouslyApplied)
}

// DeleteDefaultBindingsForSrn deletes the previously applied default
// annotation bindings of the resource identified by srn, as recorded in the
// given previouslyApplied (nil when the resource has none). Bindings that no longer
// exist are ignored.
func DeleteDefaultBindingsForSrn(ctx context.Context, m *meta.Meta, srn string, previouslyApplied []AppliedAnnotation) error {
	if m == nil {
		return nil
	}

	if srn == "" || len(previouslyApplied) == 0 {
		return nil
	}

	return deleteAppliedBindings(ctx, annotationsSDK.NewAPI(m.ScwClient()), srn, previouslyApplied)
}

// DriftDetected reports whether the default annotations of a resource have
// drifted from the previously applied bindings in the state or from the live
// bindings, and the default_annotations_applied attribute should be
// re-evaluated (forcing an in-place update). previouslyApplied is the state
// content of default_annotations_applied (nil when the resource has none),
// wishlist is the provider default annotations, liveBindings are the live
// bindings of the resource srn and liveListed reports whether they could be
// listed (when they could not, the live check is skipped).
func DriftDetected(previouslyApplied []AppliedAnnotation, wishlist map[string]string, liveBindings []*annotationsSDK.Binding, liveListed bool) bool {
	if !sameKeyValues(previouslyApplied, wishlist) {
		return true
	}

	return liveListed && bindingDrift(previouslyApplied, liveBindings)
}

// bindingDrift reports whether any previously applied binding is missing
// from the live bindings.
func bindingDrift(previouslyApplied []AppliedAnnotation, liveBindings []*annotationsSDK.Binding) bool {
	liveIDs := make(map[string]struct{}, len(liveBindings))
	for _, binding := range liveBindings {
		liveIDs[binding.ID] = struct{}{}
	}

	for _, applied := range previouslyApplied {
		if _, ok := liveIDs[applied.BindingID]; !ok {
			return true
		}
	}

	return false
}

// sameKeyValues reports whether the previously applied bindings and the
// wishlist carry the same key name to value name pairs.
func sameKeyValues(previouslyApplied []AppliedAnnotation, wishlist map[string]string) bool {
	applied := make(map[string]string, len(previouslyApplied))
	for _, entry := range previouslyApplied {
		applied[entry.KeyName] = entry.ValueName
	}

	return maps.Equal(applied, wishlist)
}
