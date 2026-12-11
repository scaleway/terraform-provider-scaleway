package dataorchestrator_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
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
