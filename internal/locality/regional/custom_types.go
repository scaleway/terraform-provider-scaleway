package regional

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var (
	_ basetypes.StringTypable                    = RegionalIDType{}
	_ basetypes.StringValuableWithSemanticEquals = RegionalIDValue{}
)

type RegionalIDType struct {
	basetypes.StringType
}

func (t RegionalIDType) Equal(o attr.Type) bool {
	other, ok := o.(RegionalIDType)
	if !ok {
		return false
	}

	return t.StringType.Equal(other.StringType)
}

func (t RegionalIDType) String() string {
	return "RegionalIDType"
}

func (t RegionalIDType) ValueFromString(
	ctx context.Context, in basetypes.StringValue,
) (basetypes.StringValuable, diag.Diagnostics) {
	return RegionalIDValue{
		StringValue: in,
	}, nil
}

func (t RegionalIDType) ValueFromTerraform(
	ctx context.Context, in tftypes.Value,
) (attr.Value, error) {
	attrValue, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}

	stringValue, ok := attrValue.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type of %T", attrValue)
	}

	stringValuable, diags := t.ValueFromString(ctx, stringValue)
	if diags.HasError() {
		return nil, fmt.Errorf(
			"unexpected error converting StringValue to StringValuable: %v", diags,
		)
	}

	return stringValuable, nil
}

func (t RegionalIDType) ValueType(ctx context.Context) attr.Value {
	return RegionalIDValue{}
}

type RegionalIDValue struct {
	basetypes.StringValue
}

func NewRegionalIDValue(value string) RegionalIDValue {
	return RegionalIDValue{
		StringValue: basetypes.NewStringValue(value),
	}
}

func NewRegionalIDNull() RegionalIDValue {
	return RegionalIDValue{
		StringValue: basetypes.NewStringNull(),
	}
}

func (v RegionalIDValue) Equal(o attr.Value) bool {
	other, ok := o.(RegionalIDValue)
	if !ok {
		return false
	}

	return v.StringValue.Equal(other.StringValue)
}

func (v RegionalIDValue) Type(ctx context.Context) attr.Type {
	return RegionalIDType{}
}

func (v RegionalIDValue) StringSemanticEquals(
	ctx context.Context, newValuable basetypes.StringValuable,
) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	newValue, ok := newValuable.(RegionalIDValue)
	if !ok {
		diags.AddError(
			"Semantic Equality Check Error",
			fmt.Sprintf("Expected RegionalIDValue, got: %T", newValuable),
		)

		return false, diags
	}

	// If one is unknown or null, we apply strict equality
	if v.IsNull() || v.IsUnknown() || newValue.IsNull() || newValue.IsUnknown() {
		return v.Equal(newValue), diags
	}

	region1, id1 := splitRegionalID(v.ValueString())
	region2, id2 := splitRegionalID(newValue.ValueString())

	// If the two regions are specified and different, trigger diff
	if region1 != "" && region2 != "" && region1 != region2 {
		return false, diags
	}

	return id1 == id2, diags
}

func splitRegionalID(raw string) (region string, id string) {
	if r, i, found := strings.Cut(raw, "/"); found {
		return r, i
	}

	return "", raw
}

func (v RegionalIDValue) ExtractID() string {
	_, id := splitRegionalID(v.ValueString())

	return id
}

func (v RegionalIDValue) ExtractRegion() string {
	region, _ := splitRegionalID(v.ValueString())

	return region
}
