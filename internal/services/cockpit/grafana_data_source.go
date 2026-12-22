package cockpit

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/cockpit/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/cockpit_grafana_data_source.md
var cockpitGrafanaDataSourceDescription string

func DataSourceCockpitGrafana() *schema.Resource {
	return &schema.Resource{
		Description: cockpitGrafanaDataSourceDescription,
		ReadContext: dataSourceCockpitGrafanaRead,
		SchemaFunc:  grafanaSchema,
	}
}

func grafanaSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"project_id": {
			Type:             schema.TypeString,
			Optional:         true,
			Computed:         true,
			Description:      "The project ID associated with the Grafana instance",
			ValidateDiagFunc: verify.IsUUID(),
		},
		"grafana_url": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The URL to access the Grafana dashboard",
		},
		"grafana_org_id": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "The ID of the Grafana organization of the project",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the Grafana instance",
		},
	}
}

func dataSourceCockpitGrafanaRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, err := NewGlobalAPI(m)
	if err != nil {
		return diag.FromErr(err)
	}

	projectID, _, err := meta.ExtractProjectID(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	grafana, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*cockpit.Grafana, error) {
		return api.GetGrafana(&cockpit.GlobalAPIGetGrafanaRequest{
			ProjectID: projectID,
		}, scw.WithContext(ctx))
	})
	if err != nil {
		if httperrors.Is404(err) {
			return diag.Errorf("Grafana instance not found for project %s. Ensure that Cockpit is activated for this project.", projectID)
		}

		return diag.FromErr(err)
	}

	d.SetId(projectID)
	_ = d.Set("project_id", projectID)
	_ = d.Set("grafana_url", grafana.GrafanaURL)
	_ = d.Set("grafana_org_id", int(grafana.GrafanaOrgID))
	_ = d.Set("srn", grafana.Srn)

	return nil
}
