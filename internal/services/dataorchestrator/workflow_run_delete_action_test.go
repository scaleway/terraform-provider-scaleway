package dataorchestrator_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	dataorchestratorSDK "github.com/scaleway/scaleway-sdk-go/api/dataorchestrator/v1alpha2"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/dataorchestrator"
)

func TestWorkflowRunDeleteActionSchema(t *testing.T) {
	ctx := t.Context()

	act := dataorchestrator.NewDeleteWorkflowRunAction()

	metadataResp := &action.MetadataResponse{}

	act.Metadata(ctx, action.MetadataRequest{ProviderTypeName: "scaleway"}, metadataResp)

	if metadataResp.TypeName != "scaleway_dataorchestrator_workflow_run_delete" {
		t.Fatalf("unexpected action type name: %s", metadataResp.TypeName)
	}

	schemaResp := &action.SchemaResponse{}

	act.Schema(ctx, action.SchemaRequest{}, schemaResp)

	if _, ok := schemaResp.Schema.Attributes["workflow_run_id"]; !ok {
		t.Fatal("workflow_run_id attribute is missing from the action schema")
	}

	if _, ok := schemaResp.Schema.Attributes["region"]; !ok {
		t.Fatal("region attribute is missing from the action schema")
	}
}

// testAccWorkflowRunDeleteStartConfig provisions the workflow definition as a
// Terraform resource and starts a run through the start action, triggered on
// after_create. wait_for_completion makes the apply wait until the run reaches a
// final (succeeded) status, which is a prerequisite for deleting a run.
const testAccWorkflowRunDeleteStartConfig = `
					resource "scaleway_dataorchestrator_workflow" "main" {
					  name         = "tf-tests-dataorchestrator-run-delete"
					  description  = "run delete"
					  region       = "fr-par"
					  version_name = "v1-0-0"
					  workflow_dsl = <<-EOT
%s
EOT

					  lifecycle {
					    action_trigger {
					      events  = [after_create]
					      actions = [action.scaleway_dataorchestrator_workflow_start.main]
					    }
					  }
					}

					action "scaleway_dataorchestrator_workflow_start" "main" {
					  config {
					    workflow_definition_id = scaleway_dataorchestrator_workflow.main.id
					    wait_for_completion    = true
					  }
					}
					`

// testAccWorkflowRunDeleteConfig applies the run delete action against the run
// that was started by the previous step. It needs the workflow_run_id, which is
// only known after the start action ran, so this config is rebuilt lazily with
// the discovered run ID right before the step is applied (see the test below).
const testAccWorkflowRunDeleteConfig = `
					resource "scaleway_dataorchestrator_workflow" "main" {
					  name         = "tf-tests-dataorchestrator-run-delete"
					  description  = "run delete"
					  region       = "fr-par"
					  version_name = "v1-0-0"
					  workflow_dsl = <<-EOT
%s
EOT
					}

					resource "terraform_data" "delete" {
					  lifecycle {
					    action_trigger {
					      events  = [after_create]
					      actions = [action.scaleway_dataorchestrator_workflow_run_delete.main]
					    }
					  }
					}

					action "scaleway_dataorchestrator_workflow_run_delete" "main" {
					  config {
					    workflow_run_id = %q
					  }
					}
					`

func isWorkflowRunDeleted(tt *acctest.TestTools, runID *string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		region, id, err := regional.ParseID(*runID)
		if err != nil {
			return err
		}

		api := dataorchestratorSDK.NewAPI(meta.ExtractScwClient(tt.Meta))

		_, err = api.GetWorkflowRun(&dataorchestratorSDK.GetWorkflowRunRequest{
			Region:        region,
			WorkflowRunID: id,
		}, scw.WithContext(tt.T.Context()))
		if err == nil {
			return fmt.Errorf("workflow run %s still exists", *runID)
		}

		if !httperrors.Is404(err) {
			return fmt.Errorf("expected workflow run %s to be deleted: %w", *runID, err)
		}

		return nil
	}
}

// captureWorkflowRunID stores the latest run ID of a workflow definition,
// in the `{region}/{id}` format, into out. The run itself was created by the
// start action during the apply.
func captureWorkflowRunID(tt *acctest.TestTools, resourceName string, out *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}

		region, id, err := regional.ParseID(rs.Primary.ID)
		if err != nil {
			return err
		}

		api := dataorchestratorSDK.NewAPI(meta.ExtractScwClient(tt.Meta))

		runs, err := api.ListWorkflowRuns(&dataorchestratorSDK.ListWorkflowRunsRequest{
			Region:               region,
			WorkflowDefinitionID: &id,
		}, scw.WithContext(tt.T.Context()))
		if err != nil {
			return fmt.Errorf("failed to list workflow runs: %w", err)
		}

		if len(runs.WorkflowRuns) == 0 {
			return fmt.Errorf("no workflow runs found for definition %s", rs.Primary.ID)
		}

		*out = regional.NewIDString(region, runs.WorkflowRuns[0].ID)

		return nil
	}
}

func TestAccActionWorkflowRunDelete_Basic(t *testing.T) {
	if acctest.IsRunningOpenTofu() {
		t.Skip("Skipping TestAccActionWorkflowRunDelete_Basic because actions are not yet supported on OpenTofu")
	}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	// The workflow run is created server-side by the start action, so its ID is
	// only known once the first step is applied. We capture it through the SDK
	// and rebuild the second step configuration with it before it runs:
	// terraform-plugin-testing copies each step element lazily during iteration,
	// so replacing steps[1].Config from the first step's checks is picked up.
	var runID string

	var steps []resource.TestStep

	steps = []resource.TestStep{
		{
			// Provision the workflow definition and start a run entirely through
			// Terraform. wait_for_completion ensures the run reaches a final status
			// (succeeded) before the step ends, as the API refuses to delete a run
			// that is not in a final status.
			Config: fmt.Sprintf(testAccWorkflowRunDeleteStartConfig, testAccWorkflowMinimalDSL),
			Check: resource.ComposeTestCheckFunc(
				isWorkflowPresent(tt, "scaleway_dataorchestrator_workflow.main"),
				isWorkflowRunCreated(tt, "scaleway_dataorchestrator_workflow.main"),
				captureWorkflowRunID(tt, "scaleway_dataorchestrator_workflow.main", &runID),
				func(_ *terraform.State) error {
					steps[1].Config = fmt.Sprintf(testAccWorkflowRunDeleteConfig, testAccWorkflowMinimalDSL, runID)

					return nil
				},
			),
		},
		{
			// Apply the run delete action against the run started in the previous
			// step and assert it is gone with a 404 on GetWorkflowRun. The
			// configuration is rebuilt with the discovered run ID right before this
			// step runs (replacing the placeholder below). As a safety net, if it
			// were ever applied unmodified, the run delete action would target a
			// non-existing run and the 404 check on the captured run ID would still
			// fail loudly since that real run would not have been deleted.
			Config: fmt.Sprintf(testAccWorkflowRunDeleteConfig, testAccWorkflowMinimalDSL, "fr-par/11111111-1111-1111-1111-111111111111"),
			Check:  isWorkflowRunDeleted(tt, &runID),
		},
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             isWorkflowDestroyed(tt),
		Steps:                    steps,
	})
}
