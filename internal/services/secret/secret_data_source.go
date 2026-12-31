package secret

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/secret_data_source.md
var secretDataSourceDescription string

func DataSourceSecret() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceSecret().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "region", "path")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"secret_id"}
	datasource.SchemaField(dsSchema, "path").ConflictsWith = []string{"secret_id"}
	dsSchema["secret_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the secret",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name", "path"},
	}
	dsSchema["organization_id"] = account.OrganizationIDOptionalSchema()
	dsSchema["project_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The project ID the resource is associated to",
		ValidateDiagFunc: verify.IsUUID(),
	}

	return &schema.Resource{
		Description: secretDataSourceDescription,
		ReadContext: DataSourceSecretRead,
		Schema:      dsSchema,
	}
}

func DataSourceSecretRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, projectID, err := newAPIWithRegionAndProjectID(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	secretID, ok := d.GetOk("secret_id")
	if ok {
		_, parsedID, _ := regional.ParseID(secretID.(string))
		secretID = parsedID
	} else {
		secretName := d.Get("name").(string)
		request := &secret.ListSecretsRequest{
			Region:         region,
			Name:           types.ExpandStringPtr(secretName),
			ProjectID:      projectID,
			OrganizationID: types.ExpandStringPtr(d.Get("organization_id")),
			Path:           types.ExpandStringPtr(d.Get("path")),
		}

		res, err := api.ListSecrets(request, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundSecret, err := datasource.FindExact(
			res.Secrets,
			func(s *secret.Secret) bool { return s.Name == secretName },
			secretName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		secretID = foundSecret.ID
	}

	regionalID := datasource.NewRegionalID(secretID, region)
	d.SetId(regionalID)

	err = d.Set("secret_id", regionalID)
	if err != nil {
		return diag.FromErr(err)
	}

	secretResponse, err := api.GetSecret(&secret.GetSecretRequest{
		Region:   region,
		SecretID: secretID.(string),
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	versionsResponse, err := api.ListSecretVersions(&secret.ListSecretVersionsRequest{
		Region:   region,
		SecretID: secretID.(string),
	}, scw.WithAllPages(), scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	setSecretState(d, secretResponse, versionsResponse)

	return nil
}
