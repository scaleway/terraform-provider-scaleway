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
	"github.com/scaleway/terraform-provider-scaleway/v2/provider"
	"github.com/stretchr/testify/assert"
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

func TestProviderResourceHasSRNAttribute(t *testing.T) {
	exceptions := []string{
		"scaleway_billing_budget",
		"scaleway_billing_budget_alert",
		"scaleway_billing_budget_alert_notification",
		"scaleway_datalab",
		"scaleway_iam_scim",
		"scaleway_iam_scim_token",
		"scaleway_key_manager_key_material",
		"scaleway_mailbox",
		"scaleway_mailbox_alias",
		"scaleway_mailbox_domain",
		"scaleway_mailbox_forwarding",
		"scaleway_messageq_deployment",
		"scaleway_messageq_user",
		"scaleway_object_bucket_policy",
		"scaleway_vpc_object_storage_private_access",
		"scaleway_webhosting",
	}

	p := provider.NewFrameworkProvider(nil)()
	for _, r := range p.Resources(t.Context()) {
		mdResp := &resource.MetadataResponse{}
		r().Metadata(t.Context(), resource.MetadataRequest{ProviderTypeName: "scaleway"}, mdResp)

		if slices.Contains(exceptions, mdResp.TypeName) {
			continue
		}

		schemaResp := &resource.SchemaResponse{}
		r().Schema(t.Context(), resource.SchemaRequest{}, schemaResp)
		_, ok := schemaResp.Schema.Attributes["srn"]

		assert.True(t, ok, "Resource %s should have an srn attribute", mdResp.TypeName)
	}
}

func TestProviderDataSourceHasSRNAttribute(t *testing.T) {
	exceptions := []string{
		"scaleway_billing_budget",
		"scaleway_billing_budget_alert",
		"scaleway_billing_budget_alert_notification",
		"scaleway_block_snapshots",
		"scaleway_cockpit_grafana_product_dashboard",
		"scaleway_cockpit_grafana_product_dashboards",
		"scaleway_datalab",
		"scaleway_datalabs",
		"scaleway_iam_scim",
		"scaleway_iam_scim_token",
		"scaleway_kafka_version",
		"scaleway_mailbox",
		"scaleway_messageq_certificate_authority",
		"scaleway_messageq_deployment",
		"scaleway_messageq_node_type",
		"scaleway_messageq_version",
		"scaleway_object_bucket_policy",
		"scaleway_rdb_instance_log",
		"scaleway_rdb_instance_logs",
		"scaleway_rdb_instance_logs_details",
		"scaleway_webhosting",
		"scaleway_webhosting_offer",
	}

	p := provider.NewFrameworkProvider(nil)()
	for _, d := range p.DataSources(t.Context()) {
		mdResp := &datasource.MetadataResponse{}
		d().Metadata(t.Context(), datasource.MetadataRequest{ProviderTypeName: "scaleway"}, mdResp)

		if slices.Contains(exceptions, mdResp.TypeName) {
			continue
		}

		schemaResp := &datasource.SchemaResponse{}
		d().Schema(t.Context(), datasource.SchemaRequest{}, schemaResp)
		_, ok := schemaResp.Schema.Attributes["srn"]

		assert.True(t, ok, "DataSource %s should have an srn attribute", mdResp.TypeName)
	}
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
