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

//go:embed descriptions/lb_backend_data_source.md
var backendDataSourceDescription string

func DataSourceBackend() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceBackend().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "lb_id")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"backend_id"}
	dsSchema["backend_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the backend",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}

	return &schema.Resource{
		Description: backendDataSourceDescription,
		ReadContext: DataSourceLbBackendRead,
		Schema:      dsSchema,
	}
}

func DataSourceLbBackendRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := lbAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	backID, ok := d.GetOk("backend_id")
	if !ok { // Get LB by name.
		backendName := d.Get("name").(string)

		res, err := api.ListBackends(&lbSDK.ZonedAPIListBackendsRequest{
			Zone: zone,
			Name: types.ExpandStringPtr(backendName),
			LBID: locality.ExpandID(d.Get("lb_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundBackend, err := datasource.FindExact(
			res.Backends,
			func(s *lbSDK.Backend) bool { return s.Name == backendName },
			backendName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		backID = foundBackend.ID
	}

	zonedID := datasource.NewZonedID(backID, zone)
	d.SetId(zonedID)

	backend, err := api.GetBackend(&lbSDK.ZonedAPIGetBackendRequest{
		Zone:      zone,
		BackendID: locality.ExpandID(backID.(string)),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return setBackendState(d, backend, zone)
}
