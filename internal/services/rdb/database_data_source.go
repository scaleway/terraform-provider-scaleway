package rdb

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
)

//go:embed descriptions/rdb_database_data_source.md
var databaseDataSourceDescription string

func DataSourceDatabase() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceDatabase().SchemaFunc())

	datasource.FixDatasourceSchemaFlags(dsSchema, true, "instance_id", "name")

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "region")

	return &schema.Resource{
		Description: databaseDataSourceDescription,
		ReadContext: DataSourceDatabaseRead,
		Schema:      dsSchema,
	}
}

func DataSourceDatabaseRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	_, region, err := newAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	instanceID, _ := d.GetOk("instance_id")
	dbName, _ := d.GetOk("name")

	_, _, err = locality.ParseLocalizedID(instanceID.(string))
	if err != nil {
		instanceID = datasource.NewRegionalID(instanceID, region)
	}

	d.SetId(fmt.Sprintf("%s/%s", instanceID, dbName.(string)))

	err = d.Set("instance_id", instanceID)
	if err != nil {
		return diag.FromErr(err)
	}

	diags := readDatabaseIntoState(ctx, d, m)
	if diags.HasError() {
		return diags
	}

	// readDatabaseIntoState clears the ID when the database does not exist, which is the
	// expected 404 behavior for the resource. A data source must instead fail explicitly.
	if d.Id() == "" {
		return diag.Errorf("database %s not found", dbName.(string))
	}

	return diags
}
