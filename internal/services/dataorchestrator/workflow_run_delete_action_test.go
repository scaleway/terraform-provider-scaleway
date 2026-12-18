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

func isWorkflowRunDeleted(tt *acctest.TestTools, runID string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		region, id, err := regional.ParseID(runID)
		if err != nil {
			return err
		}

		api := dataorchestratorSDK.NewAPI(meta.ExtractScwClient(tt.Meta))

		_, err = api.GetWorkflowRun(&dataorchestratorSDK.GetWorkflowRunRequest{
			Region:        region,
			WorkflowRunID: id,
		}, scw.WithContext(tt.T.Context()))
		if err == nil {
			return fmt.Errorf("workflow run %s still exists", runID)
		}

		if !httperrors.Is404(err) {
			return fmt.Errorf("expected workflow run %s to be deleted: %w", runID, err)
		}

		return nil
	}
}

func TestAccActionWorkflowRunDelete_Basic(t *testing.T) {
	if acctest.IsRunningOpenTofu() {
		t.Skip("Skipping TestAccActionWorkflowRunDelete_Basic because actions are not yet supported on OpenTofu")
	}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	client := meta.ExtractScwClient(tt.Meta)
	api := dataorchestratorSDK.NewAPI(client)
	ctx := tt.T.Context()

	projectID, ok := client.GetDefaultProjectID()
	if !ok {
		t.Fatal("missing default project id")
	}

	dsl := testAccWorkflowWaitDSL

	def, err := api.CreateWorkflowDefinition(&dataorchestratorSDK.CreateWorkflowDefinitionRequest{
		Region:      scw.RegionFrPar,
		ProjectID:   projectID,
		Name:        "tf-tests-dataorchestrator-run-delete",
		Description: "run delete",
		WorkflowVersion: &dataorchestratorSDK.CreateWorkflowDefinitionRequestWorkflowVersionConfig{
			Name:        "v1-0-0",
			WorkflowDsl: &dsl,
		},
	}, scw.WithContext(ctx))
	if err != nil {
		t.Fatalf("create workflow definition: %v", err)
	}

	t.Cleanup(func() {
		_ = api.DeleteWorkflowDefinition(&dataorchestratorSDK.DeleteWorkflowDefinitionRequest{
			Region:               scw.RegionFrPar,
			WorkflowDefinitionID: def.ID,
		}, scw.WithContext(ctx))
	})

	run, err := api.StartWorkflowDefinition(&dataorchestratorSDK.StartWorkflowDefinitionRequest{
		Region:               scw.RegionFrPar,
		WorkflowDefinitionID: def.ID,
	}, scw.WithContext(ctx))
	if err != nil {
		t.Fatalf("start workflow: %v", err)
	}

	run, err = waitWorkflowRunStatus(tt, scw.RegionFrPar, run.ID, dataorchestratorSDK.RunStatusRunning)
	if err != nil {
		t.Fatalf("wait until running: %v", err)
	}

	// The API only allows deleting a workflow run in a final status, so
	// terminate it first and wait for the interrupted final status.
	run, err = api.TerminateWorkflowRun(&dataorchestratorSDK.TerminateWorkflowRunRequest{
		Region:        scw.RegionFrPar,
		WorkflowRunID: run.ID,
	}, scw.WithContext(ctx))
	if err != nil {
		t.Fatalf("terminate workflow run: %v", err)
	}

	run, err = waitWorkflowRunStatus(tt, scw.RegionFrPar, run.ID, dataorchestratorSDK.RunStatusInterrupted)
	if err != nil {
		t.Fatalf("wait until interrupted: %v", err)
	}

	runID := regional.NewIDString(scw.RegionFrPar, run.ID)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWorkflowRunControlActionConfig("run_delete", runID, "delete"),
				Check:  isWorkflowRunDeleted(tt, runID),
			},
		},
	})
}
