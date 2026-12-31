package iam

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	iam "github.com/scaleway/scaleway-sdk-go/api/iam/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/iam_group_data_source.md
var groupDataSourceDescription string

func DataSourceGroup() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceGroup().SchemaFunc())

	datasource.AddOptionalFieldsToSchema(dsSchema, "name")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"group_id"}
	dsSchema["group_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the IAM group",
		ConflictsWith:    []string{"name"},
		ValidateDiagFunc: verify.IsUUID(),
	}
	dsSchema["organization_id"] = &schema.Schema{
		Type:        schema.TypeString,
		Description: "The organization_id you want to attach the resource to",
		Optional:    true,
	}

	return &schema.Resource{
		Description: groupDataSourceDescription,
		ReadContext: DataSourceIamGroupRead,
		Schema:      dsSchema,
	}
}

func DataSourceIamGroupRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api := NewAPI(m)

	groupID, groupIDExists := d.GetOk("group_id")
	if !groupIDExists {
		groupName := d.Get("name").(string)
		req := &iam.ListGroupsRequest{
			OrganizationID: types.FlattenStringPtr(account.GetOrganizationID(m, d)).(string),
			Name:           types.ExpandStringPtr(groupName),
		}

		res, err := api.ListGroups(req, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundGroup, err := datasource.FindExact(
			res.Groups,
			func(s *iam.Group) bool { return s.Name == groupName },
			groupName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		groupID = foundGroup.ID
	}

	d.SetId(groupID.(string))

	err := d.Set("group_id", groupID)
	if err != nil {
		return diag.FromErr(err)
	}

	res, err := api.GetGroup(&iam.GetGroupRequest{
		GroupID: d.Id(),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return setGroupState(d, res, false)
}
