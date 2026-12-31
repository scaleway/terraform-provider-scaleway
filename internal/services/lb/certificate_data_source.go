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

//go:embed descriptions/lb_certificate_data_source.md
var certificateDataSourceDescription string

func DataSourceCertificate() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceCertificate().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "lb_id")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"certificate_id"}
	dsSchema["certificate_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the certificate",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}

	return &schema.Resource{
		Description: certificateDataSourceDescription,
		ReadContext: DataSourceLbCertificateRead,
		Schema:      dsSchema,
	}
}

func DataSourceLbCertificateRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, err := lbAPIWithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	crtID, ok := d.GetOk("certificate_id")
	if !ok { // Get LB by name.
		certificateName := d.Get("name").(string)

		res, err := api.ListCertificates(&lbSDK.ZonedAPIListCertificatesRequest{
			Zone: zone,
			Name: types.ExpandStringPtr(certificateName),
			LBID: locality.ExpandID(d.Get("lb_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundCertificate, err := datasource.FindExact(
			res.Certificates,
			func(s *lbSDK.Certificate) bool { return s.Name == certificateName },
			certificateName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		crtID = foundCertificate.ID
	}

	zonedID := datasource.NewZonedID(crtID, zone)
	d.SetId(zonedID)

	certificate, err := api.GetCertificate(&lbSDK.ZonedAPIGetCertificateRequest{
		Zone:          zone,
		CertificateID: locality.ExpandID(crtID.(string)),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	return setCertificateState(d, certificate, zone)
}
