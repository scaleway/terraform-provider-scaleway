package instance

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/instancehelpers"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/instance_server_data_source.md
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
		ReadContext: DataSourceInstanceServerRead,

		Schema: dsSchema,
	}
}

func DataSourceInstanceServerRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := instancehelpers.InstanceAndBlockAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var uuid string

	serverID, ok := d.GetOk("server_id")
	if !ok {
		serverName := d.Get("name").(string)

		res, err := api.ListServers(&instance.ListServersRequest{
			Zone:    zone,
			Name:    types.ExpandStringPtr(serverName),
			Project: types.ExpandStringPtr(d.Get("project_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundServer, err := datasource.FindExact(
			res.Servers,
			func(s *instance.Server) bool { return s.Name == serverName },
			serverName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		uuid = foundServer.ID
	} else {
		uuid, err = locality.ExtractUUID(serverID.(string))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	zonedID := datasource.NewZonedID(uuid, zone)
	d.SetId(zonedID)
	_ = d.Set("server_id", zonedID)

	return setServerState(ctx, d, m, api, zone, uuid)
}
