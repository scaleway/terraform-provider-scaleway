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
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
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

// hasFrameworkSRNAttribute reports whether a framework schema has an "srn"
// attribute, at the top level or nested.
func hasFrameworkSRNAttribute(s any) bool {
	v := reflect.ValueOf(s)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}

	if hasSRNInFrameworkAttributes(v.FieldByName("Attributes")) {
		return true
	}

	return hasSRNInFrameworkBlocks(v.FieldByName("Blocks"))
}

func derefSchemaValue(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Interface || v.Kind() == reflect.Ptr) {
		v = v.Elem()
	}

	return v
}

func hasSRNInFrameworkAttributes(attrs reflect.Value) bool {
	if !attrs.IsValid() || attrs.Kind() != reflect.Map {
		return false
	}

	for _, name := range attrs.MapKeys() {
		if name.String() == "srn" {
			return true
		}

		a := derefSchemaValue(attrs.MapIndex(name))

		if field := a.FieldByName("AttributeTypes"); field.IsValid() && field.Kind() == reflect.Map {
			for _, nestedName := range field.MapKeys() {
				if nestedName.String() == "srn" {
					return true
				}
			}
		}

		if field := a.FieldByName("ElementType"); field.IsValid() {
			if ot, ok := field.Interface().(*basetypes.ObjectType); ok {
				for nestedName := range ot.AttributeTypes() {
					if nestedName == "srn" {
						return true
					}
				}
			}
		}

		nestedObject := derefSchemaValue(a.FieldByName("NestedObject"))

		if nestedObject.IsValid() &&
			(hasSRNInFrameworkAttributes(nestedObject.FieldByName("Attributes")) ||
				hasSRNInFrameworkBlocks(nestedObject.FieldByName("Blocks"))) {
			return true
		}
	}

	return false
}

func hasSRNInFrameworkBlocks(blocks reflect.Value) bool {
	if !blocks.IsValid() || blocks.Kind() != reflect.Map {
		return false
	}

	for _, name := range blocks.MapKeys() {
		if name.String() == "srn" {
			return true
		}

		b := derefSchemaValue(blocks.MapIndex(name))

		nestedObject := derefSchemaValue(b.FieldByName("NestedObject"))

		if hasSRNInFrameworkAttributes(b.FieldByName("Attributes")) ||
			hasSRNInFrameworkBlocks(b.FieldByName("Blocks")) ||
			hasSRNInFrameworkAttributes(nestedObject.FieldByName("Attributes")) ||
			hasSRNInFrameworkBlocks(nestedObject.FieldByName("Blocks")) {
			return true
		}
	}

	return false
}

func TestProviderResourceHasSRNAttribute(t *testing.T) {
	exceptions := []string{
		"scaleway_billing_budget",                    // wait for billing api srns
		"scaleway_billing_budget_alert",              // wait for billing api srns
		"scaleway_billing_budget_alert_notification", // wait for billing api srns
		"scaleway_datalab",                           // wait for datalab api srns
		"scaleway_iam_scim",                          // no srn on SCIM in IAM api
		"scaleway_iam_scim_token",                    // no srn on SCIM in IAM api
		"scaleway_mailbox",                           // wait for mailbox api srns
		"scaleway_mailbox_alias",                     // wait for mailbox api srns
		"scaleway_mailbox_domain",                    // wait for mailbox api srns
		"scaleway_mailbox_forwarding",                // wait for mailbox api srns
		"scaleway_object_bucket_policy",              // wait for object api srns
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

		assert.True(t, hasFrameworkSRNAttribute(schemaResp.Schema), "Resource %s should have an srn attribute", mdResp.TypeName)
	}
}

func TestProviderDataSourceHasSRNAttribute(t *testing.T) {
	exceptions := []string{
		"scaleway_billing_budget",                     // wait for billing api srns
		"scaleway_billing_budget_alert",               // wait for billing api srns
		"scaleway_billing_budget_alert_notification",  // wait for billing api srns
		"scaleway_cockpit_grafana_product_dashboard",  // no srn on dashboard in cockpit api
		"scaleway_cockpit_grafana_product_dashboards", // no srn on dashboard in cockpit api
		"scaleway_datalab",                            // wait for datalab api srns
		"scaleway_datalabs",                           // wait for datalab api srns
		"scaleway_iam_scim",                           // no srn on SCIM in IAM api
		"scaleway_iam_scim_token",                     // no srn on SCIM in IAM api
		"scaleway_kafka_version",                      // wait for kafka api srns
		"scaleway_mailbox",                            // wait for mailbox api srns
		"scaleway_messageq_certificate_authority",     // no srn on certificate-authority in messageq api
		"scaleway_object_bucket_policy",               // wait for object api srns
		"scaleway_rdb_instance_log",                   // wait for RDB api srns
		"scaleway_rdb_instance_logs",                  // wait for RDB api srns
		"scaleway_rdb_instance_logs_details",          // wait for RDB api srns
		"scaleway_webhosting",
		"scaleway_webhosting_offer", // no srn on offer in webhosting api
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

		assert.True(t, hasFrameworkSRNAttribute(schemaResp.Schema), "DataSource %s should have an srn attribute", mdResp.TypeName)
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
