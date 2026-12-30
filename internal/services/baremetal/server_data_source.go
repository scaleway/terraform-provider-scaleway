package baremetal

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/baremetal/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/baremetal_server_data_source.md
var serverDataSourceDescription string

func DataSourceServer() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceServer().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "zone", "project_id")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"server_id"}
	dsSchema["server_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the server",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}

	return &schema.Resource{
		Description: serverDataSourceDescription,
		ReadContext: DataSourceServerRead,
		Schema:      dsSchema,
	}
}

func DataSourceServerRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	serverID, ok := d.GetOk("server_id")
	if !ok { // Get server by zone and name.
		serverName := d.Get("name").(string)

		res, err := api.ListServers(&baremetal.ListServersRequest{
			Zone:      zone,
			Name:      new(serverName),
			ProjectID: types.ExpandStringPtr(d.Get("project_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundServer, err := datasource.FindExact(
			res.Servers,
			func(s *baremetal.Server) bool { return s.Name == serverName },
			serverName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		serverID = foundServer.ID
	}

	zoneID := datasource.NewZonedID(serverID, zone)
	d.SetId(zoneID)

	err = d.Set("server_id", zoneID)
	if err != nil {
		return diag.FromErr(err)
	}

	diags := ResourceServerRead(ctx, d, m)
	if diags != nil {
		return diags
	}

	if d.Id() == "" {
		return diag.Errorf("baremetal server (%s) not found", zoneID)
	}

	return nil
}
