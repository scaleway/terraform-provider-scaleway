package audittrail_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/audittrail"
)

const (
	importTestJobID = "3a20240e-9ef4-4e0d-9984-1d9db764cb7b"
	importTestOrgID = "22222222-2222-2222-2222-222222222222"
)

// importTestIdentity builds an import identity; an empty orgID leaves organization_id null
func importTestIdentity(orgID string) map[string]tftypes.Value {
	org := tftypes.NewValue(tftypes.String, nil)
	if orgID != "" {
		org = tftypes.NewValue(tftypes.String, orgID)
	}

	return map[string]tftypes.Value{
		"id":              tftypes.NewValue(tftypes.String, importTestJobID),
		"region":          tftypes.NewValue(tftypes.String, "fr-par"),
		"organization_id": org,
	}
}

func TestExportJobImportState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		identity map[string]tftypes.Value
		name     string
		importID string
		// wantOrgID is expected in both the state and the identity; empty means null
		wantOrgID string
		wantErr   bool
	}{
		{name: "identity with organization_id", identity: importTestIdentity(importTestOrgID), wantOrgID: importTestOrgID},
		{name: "identity without organization_id", identity: importTestIdentity("")},
		{name: "identity with invalid organization_id", identity: importTestIdentity("not-a-uuid"), wantErr: true},
		{name: "import ID with organization_id", importID: "fr-par/" + importTestOrgID + "/" + importTestJobID, wantOrgID: importTestOrgID},
		{name: "import ID without organization_id", importID: "fr-par/" + importTestJobID},
		{name: "import ID with invalid organization_id", importID: "fr-par/not-a-uuid/" + importTestJobID, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			r := &audittrail.ExportJobResource{}

			schemaResp := &resource.SchemaResponse{}
			r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

			identitySchemaResp := &resource.IdentitySchemaResponse{}
			r.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, identitySchemaResp)

			identityType := identitySchemaResp.IdentitySchema.Type().TerraformType(ctx)
			identityRaw := tftypes.NewValue(identityType, nil)

			if tc.identity != nil {
				identityRaw = tftypes.NewValue(identityType, tc.identity)
			}

			req := resource.ImportStateRequest{
				ID:       tc.importID,
				Identity: &tfsdk.ResourceIdentity{Schema: identitySchemaResp.IdentitySchema, Raw: identityRaw},
			}
			resp := &resource.ImportStateResponse{
				State:    tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
				Identity: &tfsdk.ResourceIdentity{Schema: identitySchemaResp.IdentitySchema, Raw: identityRaw.Copy()},
			}

			r.ImportState(ctx, req, resp)

			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("import error = %v, want error %v", resp.Diagnostics, tc.wantErr)
			}

			if tc.wantErr {
				return
			}

			var id, region, orgID, identityOrgID types.String

			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("id"), &id)...)
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("region"), &region)...)
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("organization_id"), &orgID)...)
			resp.Diagnostics.Append(resp.Identity.GetAttribute(ctx, path.Root("organization_id"), &identityOrgID)...)

			if resp.Diagnostics.HasError() {
				t.Fatalf("reading imported state: %v", resp.Diagnostics)
			}

			if id.ValueString() != "fr-par/"+importTestJobID || region.ValueString() != "fr-par" {
				t.Errorf("id = %s, region = %s, want fr-par/%s in fr-par", id, region, importTestJobID)
			}

			if orgID.ValueString() != tc.wantOrgID || identityOrgID.ValueString() != tc.wantOrgID || orgID.IsNull() != (tc.wantOrgID == "") {
				t.Errorf("organization_id = %s, identity organization_id = %s, want %q", orgID, identityOrgID, tc.wantOrgID)
			}
		})
	}
}
