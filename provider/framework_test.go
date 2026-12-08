package provider_test

import (
	"context"
	"reflect"
	"runtime"
	"slices"
	"testing"

	actionFramework "github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	ephemeralFramework "github.com/hashicorp/terraform-plugin-framework/ephemeral"
	providerFramework "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	fwschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	annotations_defaults "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/annotations/defaults"
	"github.com/scaleway/terraform-provider-scaleway/v2/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func extractActionDescriptions(ctx context.Context, a actionFramework.Action) (string, string) {
	resp := &actionFramework.SchemaResponse{}
	a.Schema(ctx, actionFramework.SchemaRequest{}, resp)

	return resp.Schema.Description, resp.Schema.MarkdownDescription
}

func extractActionSchemaMethod(action actionFramework.Action) (reflect.Type, reflect.Method, bool) {
	methodName := "Schema"
	actionType := reflect.TypeOf(action)
	method, found := actionType.MethodByName(methodName)

	return actionType, method, found
}

func TestProviderActionDescriptionsAreNotEmpty(t *testing.T) {
	p := provider.NewFrameworkProvider(nil)().(providerFramework.ProviderWithActions)
	for _, action := range p.Actions(t.Context()) {
		description, markdownDescription := extractActionDescriptions(t.Context(), action())
		actionType, method, found := extractActionSchemaMethod(action())

		if found {
			funcPtr := method.Func.Pointer()
			fn := runtime.FuncForPC(funcPtr)
			file, line := fn.FileLine(funcPtr)
			assert.NotEmpty(t, description, "Please fill up Description field in %s schema, %s:%d", actionType, file, line)
			assert.NotEmpty(t, markdownDescription, "Please fill up MarkdownDescription field in %s schema, %s:%d", actionType, file, line)
		} else {
			t.Errorf("No Schema function found of the action %s", actionType)
		}
	}
}

func extractEphemeralDescriptions(ctx context.Context, a ephemeralFramework.EphemeralResource) (string, string) {
	resp := &ephemeralFramework.SchemaResponse{}
	a.Schema(ctx, ephemeralFramework.SchemaRequest{}, resp)

	return resp.Schema.Description, resp.Schema.MarkdownDescription
}

func extractEphemeralSchemaMethod(ephemeral ephemeralFramework.EphemeralResource) (reflect.Type, reflect.Method, bool) {
	methodName := "Schema"
	ephemeralType := reflect.TypeOf(ephemeral)
	method, found := ephemeralType.MethodByName(methodName)

	return ephemeralType, method, found
}

func TestProviderEphemeralDescriptionsAreNotEmpty(t *testing.T) {
	p := provider.NewFrameworkProvider(nil)().(providerFramework.ProviderWithEphemeralResources)
	for _, ephemeral := range p.EphemeralResources(t.Context()) {
		description, markdownDescription := extractEphemeralDescriptions(t.Context(), ephemeral())
		ephemeralType, method, found := extractEphemeralSchemaMethod(ephemeral())

		if found {
			funcPtr := method.Func.Pointer()
			fn := runtime.FuncForPC(funcPtr)
			file, line := fn.FileLine(funcPtr)
			assert.NotEmpty(t, description, "Please fill up Description field in %s schema, %s:%d", ephemeralType, file, line)
			assert.NotEmpty(t, markdownDescription, "Please fill up MarkdownDescription field in %s schema, %s:%d", ephemeralType, file, line)
		} else {
			t.Errorf("No Schema function found for the ephemeral resource %s", ephemeralType)
		}
	}
}

func extractResourceDescriptions(ctx context.Context, r resource.Resource) (string, string) {
	resp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, resp)

	return resp.Schema.Description, resp.Schema.MarkdownDescription
}

func extractResourceSchemaMethod(r resource.Resource) (reflect.Type, reflect.Method, bool) {
	resourceType := reflect.TypeOf(r)
	method, found := resourceType.MethodByName("Schema")

	return resourceType, method, found
}

func TestProviderResourceDescriptionsAreNotEmpty(t *testing.T) {
	p := provider.NewFrameworkProvider(nil)()
	for _, r := range p.Resources(t.Context()) {
		description, markdownDescription := extractResourceDescriptions(t.Context(), r())
		resourceType, method, found := extractResourceSchemaMethod(r())

		if found {
			funcPtr := method.Func.Pointer()
			fn := runtime.FuncForPC(funcPtr)
			file, line := fn.FileLine(funcPtr)
			assert.NotEmpty(t, description, "Please fill up Description field in %s schema, %s:%d", resourceType, file, line)
			assert.NotEmpty(t, markdownDescription, "Please fill up MarkdownDescription field in %s schema, %s:%d", resourceType, file, line)
		} else {
			t.Errorf("No Schema function found for the resource %s", resourceType)
		}
	}
}

func extractDataSourceDescriptions(ctx context.Context, d datasource.DataSource) (string, string) {
	resp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, resp)

	return resp.Schema.Description, resp.Schema.MarkdownDescription
}

func extractDataSourceSchemaMethod(d datasource.DataSource) (reflect.Type, reflect.Method, bool) {
	dataSourceType := reflect.TypeOf(d)
	method, found := dataSourceType.MethodByName("Schema")

	return dataSourceType, method, found
}

func TestProviderDataSourceDescriptionsAreNotEmpty(t *testing.T) {
	p := provider.NewFrameworkProvider(nil)()
	for _, d := range p.DataSources(t.Context()) {
		description, markdownDescription := extractDataSourceDescriptions(t.Context(), d())
		dataSourceType, method, found := extractDataSourceSchemaMethod(d())

		if found {
			funcPtr := method.Func.Pointer()
			fn := runtime.FuncForPC(funcPtr)
			file, line := fn.FileLine(funcPtr)
			assert.NotEmpty(t, description, "Please fill up Description field in %s schema, %s:%d", dataSourceType, file, line)
			assert.NotEmpty(t, markdownDescription, "Please fill up MarkdownDescription field in %s schema, %s:%d", dataSourceType, file, line)
		} else {
			t.Errorf("No Schema function found for the data source %s", dataSourceType)
		}
	}
}

func TestProviderResourceDefaultAnnotationsAppliedAttribute(t *testing.T) {
	t.Parallel()

	p := provider.NewFrameworkProvider(nil)()
	ctx := t.Context()

	// Iteration 2 rollout: framework resources that have not yet adopted
	// the default_annotations_applied attribute (including the annotations
	// resources themselves, which are intentionally not wrapped). As a
	// resource adopts the attribute, remove it from this list.
	exceptions := []string{
		"_annotations_binding",
		"_annotations_key",
		"_annotations_value",
		"_autoscaling_group",
		"_block_snapshot",
		"_block_volume",
		"_dataorchestrator_workflow",
		"_file_filesystem",
		"_iam_saml",
		"_iam_saml_certificate",
		"_instance_template",
		"_job_trigger",
		"_partner_organization",
	}

	var missing, extra []string

	for _, r := range p.Resources(ctx) {
		r := r()

		var metaResp resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{}, &metaResp)

		var schemaResp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError())

		srnComputed := false

		if srnAttr, ok := schemaResp.Schema.Attributes["srn"]; ok {
			if sa, ok := srnAttr.(fwschema.StringAttribute); ok {
				srnComputed = sa.IsComputed()
			}
		}

		_, hasAttr := schemaResp.Schema.Attributes[annotations_defaults.DefaultAnnotationsAppliedAttribute]

		if srnComputed && !hasAttr && !slices.Contains(exceptions, metaResp.TypeName) {
			missing = append(missing, metaResp.TypeName)
		}

		if !srnComputed && hasAttr {
			extra = append(extra, metaResp.TypeName)
		}
	}

	assert.Empty(t, missing, "resources with a computed srn are missing %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)
	assert.Empty(t, extra, "resources without a computed srn have %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)

	var dsExtra []string

	for _, d := range p.DataSources(ctx) {
		d := d()

		var metaResp datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{}, &metaResp)

		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError())

		if _, ok := schemaResp.Schema.Attributes[annotations_defaults.DefaultAnnotationsAppliedAttribute]; ok {
			dsExtra = append(dsExtra, metaResp.TypeName)
		}
	}

	assert.Empty(t, dsExtra, "data sources have %s", annotations_defaults.DefaultAnnotationsAppliedAttribute)
}

func TestProviderActionNameDoesNotContainAction(t *testing.T) {
	exceptions := []string{"_instance_server_action", "_baremetal_server_action"}

	p := provider.NewFrameworkProvider(nil)().(providerFramework.ProviderWithActions)
	for _, action := range p.Actions(t.Context()) {
		resp := &actionFramework.MetadataResponse{}
		action().Metadata(t.Context(), actionFramework.MetadataRequest{}, resp)

		if !slices.Contains(exceptions, resp.TypeName) {
			assert.NotContains(t, resp.TypeName, "action")
		}
	}
}
