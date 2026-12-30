package k8s

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/k8s/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/cluster_datasource.md
var clusterDataSourceDescription string

func DataSourceCluster() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceCluster().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "region", "project_id")
	delete(dsSchema, "delete_additional_resources")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"cluster_id"}
	dsSchema["cluster_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the cluster",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name"},
	}

	return &schema.Resource{
		ReadContext: DataSourceK8SClusterRead,
		Description: clusterDataSourceDescription,
		Schema:      dsSchema,
	}
}

func DataSourceK8SClusterRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	k8sAPI, region, err := newAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	var uuid string

	clusterID, ok := d.GetOk("cluster_id")
	if !ok {
		clusterName := d.Get("name").(string)

		res, err := k8sAPI.ListClusters(&k8s.ListClustersRequest{
			Region:    region,
			Name:      types.ExpandStringPtr(clusterName),
			ProjectID: types.ExpandStringPtr(d.Get("project_id")),
		}, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}

		foundCluster, err := datasource.FindExact(
			res.Clusters,
			func(s *k8s.Cluster) bool { return s.Name == clusterName },
			clusterName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		uuid = foundCluster.ID
	} else {
		uuid, err = locality.ExtractUUID(clusterID.(string))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	regionalizedID := datasource.NewRegionalID(uuid, region)
	d.SetId(regionalizedID)
	_ = d.Set("cluster_id", regionalizedID)

	cluster, err := waitCluster(ctx, k8sAPI, region, uuid, d.Timeout(schema.TimeoutRead))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	return setClusterState(ctx, d, cluster, k8sAPI)
}
