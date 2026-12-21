package baremetal

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/baremetal/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/baremetal_os_data_source.md
var osDataSourceDescription string

func DataSourceOS() *schema.Resource {
	return &schema.Resource{
		Description: osDataSourceDescription,
		ReadContext: DataSourceOSRead,
		SchemaFunc:  osSchema,
	}
}

func osSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Exact label of the desired image",
			ConflictsWith: []string{"os_id"},
		},
		"version": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Version string of the desired OS",
			ConflictsWith: []string{"os_id"},
		},
		"os_id": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The ID of the os",
			ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
			ConflictsWith:    []string{"name"},
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the os",
		},
		"zone": zonal.Schema(),
	}
}

func DataSourceOSRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var osVersion, osName, osSrn string

	osID, ok := d.GetOk("os_id")
	if ok {
		// We fetch the name and version using the os id
		osID = d.Get("os_id")

		res, err := api.GetOS(&baremetal.GetOSRequest{
			Zone: zone,
			OsID: osID.(string),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		osVersion = res.Version
		osName = res.Name
		osSrn = res.Srn
	} else {
		// Get server by zone and name.
		res, err := api.ListOS(&baremetal.ListOSRequest{
			Zone: zone,
		}, scw.WithAllPages(), scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		if len(res.Os) == 0 {
			return diag.FromErr(fmt.Errorf("no os found with the name %s", d.Get("name")))
		}

		for _, os := range res.Os {
			if os.Name == d.Get("name") && os.Version == d.Get("version") {
				osID, osVersion, osName, osSrn = os.ID, os.Version, os.Name, os.Srn

				break
			}
		}
	}

	zoneID := datasource.NewZonedID(osID, zone)
	d.SetId(zoneID)

	_ = d.Set("os_id", zoneID)
	_ = d.Set("zone", zone)
	_ = d.Set("name", osName)
	_ = d.Set("version", osVersion)
	_ = d.Set("srn", osSrn)

	return nil
}
