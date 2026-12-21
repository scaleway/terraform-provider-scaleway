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

//go:embed descriptions/baremetal_option_data_source.md
var optionDataSourceDescription string

func DataSourceOption() *schema.Resource {
	return &schema.Resource{
		Description: optionDataSourceDescription,
		ReadContext: dataSourceOptionRead,
		SchemaFunc:  optionSchema,
	}
}

func optionSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:          schema.TypeString,
			Optional:      true,
			Description:   "Exact label of the desired option",
			ConflictsWith: []string{"option_id"},
		},
		"option_id": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The ID of the option",
			ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
			ConflictsWith:    []string{"name"},
		},
		"manageable": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Is false if the option could not be added or removed",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the option",
		},
		"zone": zonal.Schema(),
	}
}

func dataSourceOptionRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var match *baremetal.Option

	optionID, ok := d.GetOk("option_id")
	if ok {
		match, err = api.GetOption(&baremetal.GetOptionRequest{
			Zone:     zone,
			OptionID: optionID.(string),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	} else {
		res, err := api.ListOptions(&baremetal.ListOptionsRequest{
			Zone: zone,
		}, scw.WithAllPages(), scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		if len(res.Options) == 0 {
			return diag.FromErr(fmt.Errorf("no option found with the name %s", d.Get("name")))
		}

		for _, option := range res.Options {
			if option.Name == d.Get("name") {
				match = option
			}
		}

		if match == nil {
			return diag.FromErr(fmt.Errorf("no option found with the name %s", d.Get("name")))
		}
	}

	zoneID := datasource.NewZonedID(match.ID, zone)
	d.SetId(zoneID)

	_ = d.Set("option_id", zoneID)
	_ = d.Set("zone", zone)
	_ = d.Set("name", match.Name)
	_ = d.Set("manageable", match.Manageable)
	_ = d.Set("srn", match.Srn)

	return nil
}
