package registry

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/registry/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
)

//go:embed descriptions/registry_namespace_resource.md
var namespaceResourceDescription string

func ResourceNamespace() *schema.Resource {
	return &schema.Resource{
		Description:   namespaceResourceDescription,
		CreateContext: ResourceNamespaceCreate,
		ReadContext:   ResourceNamespaceRead,
		UpdateContext: ResourceNamespaceUpdate,
		DeleteContext: ResourceNamespaceDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultNamespaceTimeout),
			Read:    schema.DefaultTimeout(defaultNamespaceTimeout),
			Update:  schema.DefaultTimeout(defaultNamespaceTimeout),
			Delete:  schema.DefaultTimeout(defaultNamespaceTimeout),
			Default: schema.DefaultTimeout(defaultNamespaceTimeout),
		},
		SchemaVersion: 0,
		SchemaFunc:    namespaceSchema,
	}
}

func namespaceSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
			Description: "The name of the container registry namespace",
		},
		"description": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The description of the container registry namespace",
		},
		"is_public": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Define the default visibility policy",
		},
		"endpoint": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The endpoint reachable by docker",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the namespace",
		},
		"region":          regional.Schema(),
		"organization_id": account.OrganizationIDSchema(),
		"project_id":      account.ProjectIDSchema(),
	}
}

func ResourceNamespaceCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, err := NewAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	ns, err := api.CreateNamespace(&registry.CreateNamespaceRequest{
		Region:      region,
		ProjectID:   types.ExpandStringPtr(d.Get("project_id")),
		Name:        d.Get("name").(string),
		Description: d.Get("description").(string),
		IsPublic:    d.Get("is_public").(bool),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(regional.NewIDString(region, ns.ID))

	_, err = WaitForNamespace(ctx, api, region, ns.ID, d.Timeout(schema.TimeoutCreate))
	if err != nil {
		return diag.FromErr(err)
	}

	return ResourceNamespaceRead(ctx, d, m)
}

func ResourceNamespaceRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, id, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	ns, err := WaitForNamespace(ctx, api, region, id, d.Timeout(schema.TimeoutRead))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	_ = d.Set("name", ns.Name)
	_ = d.Set("description", ns.Description)
	_ = d.Set("organization_id", ns.OrganizationID)
	_ = d.Set("project_id", ns.ProjectID)
	_ = d.Set("is_public", ns.IsPublic)
	_ = d.Set("endpoint", ns.Endpoint)
	_ = d.Set("srn", ns.Srn)
	_ = d.Set("region", ns.Region)

	return nil
}

func ResourceNamespaceUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, id, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = WaitForNamespace(ctx, api, region, id, d.Timeout(schema.TimeoutUpdate))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	if d.HasChanges("description", "is_public") {
		if _, err := api.UpdateNamespace(&registry.UpdateNamespaceRequest{
			Region:      region,
			NamespaceID: id,
			Description: types.ExpandUpdatedStringPtr(d.Get("description")),
			IsPublic:    new(d.Get("is_public").(bool)),
		}, scw.WithContext(ctx)); err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceNamespaceRead(ctx, d, m)
}

func ResourceNamespaceDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, id, err := NewAPIWithRegionAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	_, err = WaitForNamespace(ctx, api, region, id, d.Timeout(schema.TimeoutDelete))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	_, err = api.DeleteNamespace(&registry.DeleteNamespaceRequest{
		Region:      region,
		NamespaceID: id,
	}, scw.WithContext(ctx))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	_, err = waitForNamespaceDelete(ctx, api, region, id, d.Timeout(schema.TimeoutDelete))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}
