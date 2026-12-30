package vpc

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/vpc/v2"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/vpc_private_network_data_source.md
var privateNetworkDataSourceDescription string

func DataSourcePrivateNetwork() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourcePrivateNetwork().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "name", "project_id", "region")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"private_network_id"}
	dsSchema["vpc_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the vpc to which the private network belongs to",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"private_network_id"},
	}
	dsSchema["private_network_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the private network",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name", "vpc_id"},
	}

	return &schema.Resource{
		Description: privateNetworkDataSourceDescription,
		Schema:      dsSchema,
		ReadContext: DataSourceVPCPrivateNetworkRead,
	}
}

func DataSourceVPCPrivateNetworkRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	vpcAPI, region, err := vpcAPIWithRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	privateNetworkID, ok := d.GetOk("private_network_id")
	if !ok {
		pnName := d.Get("name").(string)

		res, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*vpc.ListPrivateNetworksResponse, error) {
			return vpcAPI.ListPrivateNetworks(
				&vpc.ListPrivateNetworksRequest{
					Name:      types.ExpandStringPtr(pnName),
					Region:    region,
					ProjectID: types.ExpandStringPtr(d.Get("project_id")),
					VpcID:     types.ExpandStringPtr(locality.ExpandID(d.Get("vpc_id"))),
				}, scw.WithContext(ctx))
		})
		if err != nil {
			return diag.FromErr(err)
		}

		foundPN, err := datasource.FindExact(
			res.PrivateNetworks,
			func(s *vpc.PrivateNetwork) bool { return s.Name == pnName },
			pnName,
		)
		if err != nil {
			return diag.FromErr(err)
		}

		privateNetworkID = foundPN.ID
	}

	regionalID := datasource.NewRegionalID(privateNetworkID, region)
	d.SetId(regionalID)
	_ = d.Set("private_network_id", regionalID)

	pn, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*vpc.PrivateNetwork, error) {
		return vpcAPI.GetPrivateNetwork(&vpc.GetPrivateNetworkRequest{
			PrivateNetworkID: regional.ExpandID(privateNetworkID).ID,
			Region:           region,
		}, scw.WithContext(ctx))
	})
	if err != nil {
		return diag.FromErr(err)
	}

	return setPrivateNetworkState(d, m, pn)
}
