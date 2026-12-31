package lb

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	lbSDK "github.com/scaleway/scaleway-sdk-go/api/lb/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/lb_frontend_data_source.md
var frontendDataSourceDescription string

func DataSourceFrontend() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceFrontend().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "lb_id")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"frontend_id"}
	dsSchema["frontend_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the frontend",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}

	return &schema.Resource{
		Description: frontendDataSourceDescription,
		ReadContext: DataSourceLbFrontendRead,
		Schema:      dsSchema,
	}
}

func DataSourceLbFrontendRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := lbAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	frontID, ok := d.GetOk("frontend_id")
	if !ok { // Get LB by name.
		frontName := d.Get("name").(string)

		res, err := api.ListFrontends(&lbSDK.ZonedAPIListFrontendsRequest{
			Zone: zone,
			Name: types.ExpandStringPtr(frontName),
			LBID: locality.ExpandID(d.Get("lb_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundFront, err := datasource.FindExact(
			res.Frontends,
			func(s *lbSDK.Frontend) bool { return s.Name == frontName },
			frontName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		frontID = foundFront.ID
	}

	zonedID := datasource.NewZonedID(frontID, zone)
	d.SetId(zonedID)

	frontend, err := api.GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
		Zone:       zone,
		FrontendID: locality.ExpandID(frontID.(string)),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	var acls []*lbSDK.ACL

	resACL, err := api.ListACLs(&lbSDK.ZonedAPIListACLsRequest{
		Zone:       zone,
		FrontendID: locality.ExpandID(frontID.(string)),
	}, scw.WithAllPages(), scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	acls = resACL.ACLs

	return setFrontendState(d, frontend, zone, acls, false)
}
