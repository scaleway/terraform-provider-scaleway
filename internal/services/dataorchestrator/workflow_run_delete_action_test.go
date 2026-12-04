package dataorchestrator_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/dataorchestrator"
)

func TestWorkflowRunDeleteActionSchema(t *testing.T) {
	act := dataorchestrator.NewDeleteWorkflowRunAction()

	metadataResp := &action.MetadataResponse{}

	act.Metadata(context.Background(), action.MetadataRequest{ProviderTypeName: "scaleway"}, metadataResp)

	if metadataResp.TypeName != "scaleway_dataorchestrator_workflow_run_delete" {
		t.Fatalf("unexpected action type name: %s", metadataResp.TypeName)
	}

	schemaResp := &action.SchemaResponse{}

	act.Schema(context.Background(), action.SchemaRequest{}, schemaResp)

	if _, ok := schemaResp.Schema.Attributes["workflow_run_id"]; !ok {
		t.Fatal("workflow_run_id attribute is missing from the action schema")
	}

	if _, ok := schemaResp.Schema.Attributes["region"]; !ok {
		t.Fatal("region attribute is missing from the action schema")
	}
}
