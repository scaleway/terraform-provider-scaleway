package annotations_defaults

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	frameworkSchema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkv2Schema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// DefaultAnnotationsAppliedAttribute is the name of the computed attribute
// every wrapped resource declares. It records the default annotation
// bindings the provider applied to the resource.
const DefaultAnnotationsAppliedAttribute = "default_annotations_applied"

const defaultAnnotationsAppliedDescription = "The default annotation bindings applied to this resource by the provider, one entry per binding created from the provider `default_annotations` configuration. " +
	"Computed by the provider and kept in the resource state so that provider-created bindings can be identified, updated and cleaned up."

var defaultAnnotationsAppliedAttrTypes = map[string]attr.Type{
	"binding_id": types.StringType,
	"key_name":   types.StringType,
	"value_name": types.StringType,
}

type AppliedAnnotationModel struct {
	BindingID types.String `tfsdk:"binding_id"`
	KeyName   types.String `tfsdk:"key_name"`
	ValueName types.String `tfsdk:"value_name"`
}

func DefaultAnnotationsAppliedAttributeFw() frameworkSchema.ListNestedAttribute {
	return frameworkSchema.ListNestedAttribute{
		Computed:    true,
		Description: defaultAnnotationsAppliedDescription,
		NestedObject: frameworkSchema.NestedAttributeObject{
			Attributes: map[string]frameworkSchema.Attribute{
				"binding_id": frameworkSchema.StringAttribute{
					Computed:    true,
					Description: "The ID of the annotation binding.",
				},
				"key_name": frameworkSchema.StringAttribute{
					Computed:    true,
					Description: "The name of the annotation key.",
				},
				"value_name": frameworkSchema.StringAttribute{
					Computed:    true,
					Description: "The name of the annotation value.",
				},
			},
		},
	}
}

func DefaultAnnotationsAppliedEmptyFw() types.List {
	l, _ := types.ListValue(types.ObjectType{AttrTypes: defaultAnnotationsAppliedAttrTypes}, nil)

	return l
}

func DefaultAnnotationsAppliedUnknownFw() types.List {
	return types.ListUnknown(types.ObjectType{AttrTypes: defaultAnnotationsAppliedAttrTypes})
}

func DefaultAnnotationsAppliedAttributeSDKv2() *sdkv2Schema.Schema {
	return &sdkv2Schema.Schema{
		Computed:    true,
		Type:        sdkv2Schema.TypeList,
		Description: defaultAnnotationsAppliedDescription,
		Elem: &sdkv2Schema.Resource{
			Schema: map[string]*sdkv2Schema.Schema{
				"binding_id": {
					Type:        sdkv2Schema.TypeString,
					Computed:    true,
					Description: "The ID of the annotation binding.",
				},
				"key_name": {
					Type:        sdkv2Schema.TypeString,
					Computed:    true,
					Description: "The name of the annotation key.",
				},
				"value_name": {
					Type:        sdkv2Schema.TypeString,
					Computed:    true,
					Description: "The name of the annotation value.",
				},
			},
		},
	}
}

func appliedAnnotationsToFramework(entries []AppliedAnnotation) any {
	if len(entries) == 0 {
		return DefaultAnnotationsAppliedEmptyFw()
	}

	models := make([]AppliedAnnotationModel, len(entries))
	for i, entry := range entries {
		models[i] = AppliedAnnotationModel{
			BindingID: types.StringValue(entry.BindingID),
			KeyName:   types.StringValue(entry.KeyName),
			ValueName: types.StringValue(entry.ValueName),
		}
	}

	return models
}

func modelsToAppliedAnnotations(models []AppliedAnnotationModel) []AppliedAnnotation {
	entries := make([]AppliedAnnotation, 0, len(models))
	for _, model := range models {
		entries = append(entries, AppliedAnnotation{
			BindingID: model.BindingID.ValueString(),
			KeyName:   model.KeyName.ValueString(),
			ValueName: model.ValueName.ValueString(),
		})
	}

	return entries
}

func appliedAnnotationsToRaw(entries []AppliedAnnotation) any {
	if len(entries) == 0 {
		return []any{}
	}

	raw := make([]any, len(entries))
	for i, entry := range entries {
		raw[i] = map[string]any{
			"binding_id": entry.BindingID,
			"key_name":   entry.KeyName,
			"value_name": entry.ValueName,
		}
	}

	return raw
}

func rawToAppliedAnnotations(raw any) []AppliedAnnotation {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}

	entries := make([]AppliedAnnotation, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}

		entry := AppliedAnnotation{}
		entry.BindingID, _ = obj["binding_id"].(string)
		entry.KeyName, _ = obj["key_name"].(string)
		entry.ValueName, _ = obj["value_name"].(string)
		entries = append(entries, entry)
	}

	return entries
}
