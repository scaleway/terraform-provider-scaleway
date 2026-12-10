package annotations_defaults_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	annotationsSDK "github.com/scaleway/scaleway-sdk-go/api/annotations/v1"
	iamSDK "github.com/scaleway/scaleway-sdk-go/api/iam/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	annotationstestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/annotations/testfuncs"
	blocktestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/block/testfuncs"
)

// checkDefaultBindings asserts that the live bindings of the first
// scaleway_annotations_key of the state carry exactly the given value names.
// An empty wantValueNames asserts that no binding of the key exists.
func checkDefaultBindings(tt *acctest.TestTools, wantValueNames []string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		var keyID string

		for _, rs := range state.RootModule().Resources {
			if rs.Type == "scaleway_annotations_key" {
				keyID = rs.Primary.ID
			}
		}

		if keyID == "" {
			return nil
		}

		wantValueIDs := make(map[string]bool, len(wantValueNames))

		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_annotations_value" {
				continue
			}

			if slices.Contains(wantValueNames, rs.Primary.Attributes["name"]) {
				wantValueIDs[rs.Primary.ID] = true
			}
		}

		api := annotationsSDK.NewAPI(tt.Meta.ScwClient())

		bindings, err := api.ListBindings(&annotationsSDK.ListBindingsRequest{}, scw.WithAllPages())
		if err != nil {
			return err
		}

		gotValueIDs := map[string]bool{}

		for _, binding := range bindings.Bindings {
			if binding.Key == nil || binding.Key.ID != keyID || binding.Value == nil {
				continue
			}

			gotValueIDs[binding.Value.ID] = true
		}

		if len(gotValueIDs) != len(wantValueIDs) {
			return fmt.Errorf("key %s has %d binding(s), want %d", keyID, len(gotValueIDs), len(wantValueIDs))
		}

		for valueID := range gotValueIDs {
			if !wantValueIDs[valueID] {
				return fmt.Errorf("key %s has a binding for unexpected value %s", keyID, valueID)
			}
		}

		return nil
	}
}

func checkIamGroupsDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		api := iamSDK.NewAPI(tt.Meta.ScwClient())

		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_iam_group" {
				continue
			}

			_, err := api.GetGroup(&iamSDK.GetGroupRequest{GroupID: rs.Primary.ID})
			if err == nil {
				return fmt.Errorf("iam group (%s) still exists", rs.Primary.ID)
			}

			if !httperrors.Is404(err) {
				return err
			}
		}

		return nil
	}
}

// TestAccAnnotationsDefaults_Framework_RemovedKey covers R9.1: a key removed
// from the provider default_annotations is unbound from the resource on the
// next update, based on the previously applied bindings in the state.
func TestAccAnnotationsDefaults_Framework_RemovedKey(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			blocktestfuncs.IsVolumeDestroyed(tt),
			annotationstestfuncs.IsAnnotationsKeyDestroyed(tt),
			annotationstestfuncs.IsAnnotationsValueDestroyed(tt),
			checkDefaultBindings(tt, nil),
		),
		Steps: []resource.TestStep{
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_removed_key = "value-a"
						}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_removed_key"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "main" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_block_volume" "main" {
						name       = "tf-test-defaults-removed-key"
						size_in_gb = 20
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.main]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					blocktestfuncs.IsVolumePresent(tt, "scaleway_block_volume.main"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.#", "1"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.key_name", "tf_test_defaults_removed_key"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.value_name", "value-a"),
					checkDefaultBindings(tt, []string{"value-a"}),
				),
			},
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_removed_key"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "main" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_block_volume" "main" {
						name       = "tf-test-defaults-removed-key"
						size_in_gb = 20
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.main]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.#", "0"),
					checkDefaultBindings(tt, nil),
				),
			},
		},
	})
}

// TestAccAnnotationsDefaults_SDKv2_LateKey covers R9.2: when the first apply
// cannot resolve the default annotations (the key does not exist yet), the
// binding is retried on a later apply once the key and value resources are
// added, without any other change on the target resource.
func TestAccAnnotationsDefaults_SDKv2_LateKey(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			checkIamGroupsDestroyed(tt),
			annotationstestfuncs.IsAnnotationsKeyDestroyed(tt),
			annotationstestfuncs.IsAnnotationsValueDestroyed(tt),
			checkDefaultBindings(tt, nil),
		),
		Steps: []resource.TestStep{
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: `
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_late_key = "value-a"
						}
					}

					resource "scaleway_iam_group" "main" {
						name = "tf-test-defaults-late-key"
					}
				`,
				Check: checkDefaultBindings(tt, nil),
			},
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_late_key = "value-a"
						}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_late_key"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "main" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_iam_group" "main" {
						name       = "tf-test-defaults-late-key"
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.main]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.#", "1"),
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.0.key_name", "tf_test_defaults_late_key"),
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.0.value_name", "value-a"),
					checkDefaultBindings(tt, []string{"value-a"}),
				),
			},
		},
	})
}

// TestAccAnnotationsDefaults_Framework_ValueRotation covers the value
// rotation case: changing the value of a default annotation rebinds the
// resource to the new value on the next update.
func TestAccAnnotationsDefaults_Framework_ValueRotation(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			blocktestfuncs.IsVolumeDestroyed(tt),
			annotationstestfuncs.IsAnnotationsKeyDestroyed(tt),
			annotationstestfuncs.IsAnnotationsValueDestroyed(tt),
			checkDefaultBindings(tt, nil),
		),
		Steps: []resource.TestStep{
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_rotation = "value-a"
						}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_rotation"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "a" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_block_volume" "main" {
						name       = "tf-test-defaults-rotation"
						size_in_gb = 20
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.a]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					blocktestfuncs.IsVolumePresent(tt, "scaleway_block_volume.main"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.#", "1"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.key_name", "tf_test_defaults_rotation"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.value_name", "value-a"),
					checkDefaultBindings(tt, []string{"value-a"}),
				),
			},
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_rotation = "value-b"
						}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_rotation"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "a" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_annotations_value" "b" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-b"
					}

					resource "scaleway_block_volume" "main" {
						name       = "tf-test-defaults-rotation"
						size_in_gb = 20
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.a, scaleway_annotations_value.b]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.#", "1"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.key_name", "tf_test_defaults_rotation"),
					resource.TestCheckResourceAttr("scaleway_block_volume.main", "default_annotations_applied.0.value_name", "value-b"),
					checkDefaultBindings(tt, []string{"value-b"}),
				),
			},
		},
	})
}

// TestAccAnnotationsDefaults_SDKv2_Bootstrap covers the existing-state
// bootstrap: a resource created without default annotations gets its binding
// created and recorded, when the provider default_annotations
// are enabled on a later apply.
func TestAccAnnotationsDefaults_SDKv2_Bootstrap(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			checkIamGroupsDestroyed(tt),
			annotationstestfuncs.IsAnnotationsKeyDestroyed(tt),
			annotationstestfuncs.IsAnnotationsValueDestroyed(tt),
			checkDefaultBindings(tt, nil),
		),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_iam_group" "main" {
						name = "tf-test-defaults-bootstrap"
					}
				`,
				Check: resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.#", "0"),
			},
			{
				// lintignore:AT004 // provider-level default_annotations can only be set via a provider block
				Config: fmt.Sprintf(`
					provider "scaleway" {
						default_annotations = {
							tf_test_defaults_bootstrap = "value-a"
						}
					}

					resource "scaleway_annotations_key" "main" {
						name            = "tf_test_defaults_bootstrap"
						organization_id = "%[1]s"
					}

					resource "scaleway_annotations_value" "main" {
						key_id = scaleway_annotations_key.main.id
						name   = "value-a"
					}

					resource "scaleway_iam_group" "main" {
						name       = "tf-test-defaults-bootstrap"
						depends_on = [scaleway_annotations_key.main, scaleway_annotations_value.main]
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.#", "1"),
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.0.key_name", "tf_test_defaults_bootstrap"),
					resource.TestCheckResourceAttr("scaleway_iam_group.main", "default_annotations_applied.0.value_name", "value-a"),
					checkDefaultBindings(tt, []string{"value-a"}),
				),
			},
		},
	})
}
