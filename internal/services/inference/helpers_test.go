package inference_test

import (
	inferenceSDK "github.com/scaleway/scaleway-sdk-go/api/inference/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
)

// IsNodeTypeAvailable returns true if the given node type has available stock in the default region.
func IsNodeTypeAvailable(nodeTypeName string, tt *acctest.TestTools) bool {
	client := tt.Meta.ScwClient()

	region, exists := client.GetDefaultRegion()
	if !exists {
		return false
	}

	api := inferenceSDK.NewAPI(client)

	nodeTypes, err := api.ListNodeTypes(&inferenceSDK.ListNodeTypesRequest{
		Region: region,
	})
	if err != nil {
		return false
	}

	for _, nodeType := range nodeTypes.NodeTypes {
		if nodeType.Name == nodeTypeName && nodeType.StockStatus == inferenceSDK.NodeTypeStockAvailable {
			return true
		}
	}

	return false
}
