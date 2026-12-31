package container

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/container/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/container_data_source.md
var containerDataSourceDescription string

func DataSourceContainer() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceContainer().SchemaFunc())

	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "region")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"container_id"}
	dsSchema["container_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the Container",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}
	dsSchema["namespace_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Required:         true,
		Description:      "The ID of the Container namespace",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
	}
	dsSchema["project_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the project to filter the Container",
		ValidateDiagFunc: verify.IsUUID(),
	}

	return &schema.Resource{
		Description: containerDataSourceDescription,
		ReadContext: DataSourceContainerRead,
		Schema:      dsSchema,
	}
}

func DataSourceContainerRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, region, err := newAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	containerID, ok := d.GetOk("container_id")
	namespaceID := d.Get("namespace_id")

	if !ok {
		containerName := d.Get("name").(string)

		res, err := api.ListContainers(&container.ListContainersRequest{
			Region:      region,
			Name:        types.ExpandStringPtr(containerName),
			NamespaceID: new(locality.ExpandID(namespaceID)),
			ProjectID:   types.ExpandStringPtr(d.Get("project_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundContainer, err := datasource.FindExact(
			res.Containers,
			func(s *container.Container) bool { return s.Name == containerName },
			containerName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		containerID = foundContainer.ID
	}

	regionalID := datasource.NewRegionalID(containerID, region)
	d.SetId(regionalID)
	_ = d.Set("container_id", regionalID)

	return ResourceContainerRead(ctx, d, m)
}
