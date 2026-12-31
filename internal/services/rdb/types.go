package rdb

import (
	"errors"
	"fmt"
	"maps"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/scaleway/scaleway-sdk-go/api/rdb/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
)

func flattenInstanceSettings(settings []*rdb.InstanceSetting) any {
	res := make(map[string]string)
	for _, value := range settings {
		res[value.Name] = value.Value
	}

	return res
}

func expandInstanceSettings(i any) []*rdb.InstanceSetting {
	rawRule := i.(map[string]any)
	res := make([]*rdb.InstanceSetting, 0, len(rawRule))

	for key, value := range rawRule {
		res = append(res, &rdb.InstanceSetting{
			Name:  key,
			Value: value.(string),
		})
	}

	return res
}

func expandInstanceSettingsFromMap(m map[string]string) []*rdb.InstanceSetting {
	raw := make(map[string]any, len(m))
	for key, value := range m {
		raw[key] = value
	}

	return expandInstanceSettings(raw)
}

func instanceSettingsMapFromInterface(i any) map[string]string {
	if i == nil {
		return nil
	}

	raw, ok := i.(map[string]any)
	if !ok || len(raw) == 0 {
		return nil
	}

	out := make(map[string]string, len(raw))
	for key, value := range raw {
		out[key] = value.(string)
	}

	return out
}

// MergeInstanceSettings overlays user-managed settings onto the current API settings.
// Keys present in oldManaged but absent from newManaged are dropped from the result.
func MergeInstanceSettings(current, oldManaged, newManaged map[string]string) map[string]string {
	merged := make(map[string]string, len(current)+len(newManaged))
	maps.Copy(merged, current)

	for key := range oldManaged {
		if _, ok := newManaged[key]; !ok {
			delete(merged, key)
		}
	}

	maps.Copy(merged, newManaged)

	return merged
}

// FilterInstanceSettings keeps only keys present in configKeys (from raw Terraform config).
func FilterInstanceSettings(all map[string]string, configKeys map[string]bool) map[string]string {
	out := make(map[string]string, len(configKeys))
	for key := range configKeys {
		if value, ok := all[key]; ok {
			out[key] = value
		}
	}

	return out
}

func expandPrivateNetwork(data any, exist bool, ipamConfig *bool, staticConfig *string) ([]*rdb.EndpointSpec, diag.Diagnostics) {
	if data == nil || !exist {
		return nil, nil
	}

	var diags diag.Diagnostics

	res := make([]*rdb.EndpointSpec, 0, len(data.([]any)))

	for _, pn := range data.([]any) {
		r := pn.(map[string]any)
		spec := &rdb.EndpointSpec{
			PrivateNetwork: &rdb.EndpointSpecPrivateNetwork{
				PrivateNetworkID: locality.ExpandID(r["pn_id"].(string)),
				IpamConfig:       &rdb.EndpointSpecPrivateNetworkIpamConfig{},
			},
		}

		if staticConfig != nil {
			ip, err := types.ExpandIPNet(*staticConfig)
			if err != nil {
				return nil, append(diags, diag.FromErr(fmt.Errorf("failed to parse private_network ip_net (%s): %w", r["ip_net"], err))...)
			}

			spec.PrivateNetwork.ServiceIP = &ip
			spec.PrivateNetwork.IpamConfig = nil

			if ipamConfig != nil && *ipamConfig {
				diags = append(diags, diag.Diagnostic{
					Severity: diag.Warning,
					Detail:   "`ip_net` field is set so `enable_ipam` field will be ignored",
				})
			}
		} else if ipamConfig == nil || !*ipamConfig {
			return nil, diag.FromErr(errors.New("at least one of `ip_net` or `enable_ipam` (set to true) must be set"))
		}

		res = append(res, spec)
	}

	return res, diags
}

func expandLoadBalancer() *rdb.EndpointSpec {
	return &rdb.EndpointSpec{
		LoadBalancer: &rdb.EndpointSpecLoadBalancer{},
	}
}

func flattenPrivateNetwork(endpoints []*rdb.Endpoint) (any, bool) {
	pnI := []map[string]any(nil)

	for _, endpoint := range endpoints {
		if endpoint.PrivateNetwork != nil {
			pn := endpoint.PrivateNetwork

			fetchRegion, err := pn.Zone.Region()
			if err != nil {
				return diag.FromErr(err), false
			}

			pnRegionalID := regional.NewIDString(fetchRegion, pn.PrivateNetworkID)

			serviceIP, err := types.FlattenIPNet(pn.ServiceIP)
			if err != nil {
				return pnI, false
			}

			enableIpam := false
			if endpoint.PrivateNetwork.ProvisioningMode == rdb.EndpointPrivateNetworkDetailsProvisioningModeIpam {
				enableIpam = true
			}

			pnI = append(pnI, map[string]any{
				"endpoint_id": endpoint.ID,
				"ip":          types.FlattenIPPtr(endpoint.IP),
				"port":        int(endpoint.Port),
				"name":        endpoint.Name,
				"ip_net":      serviceIP,
				"pn_id":       pnRegionalID,
				"hostname":    types.FlattenStringPtr(endpoint.Hostname),
				"enable_ipam": enableIpam,
				"zone":        pn.Zone,
			})

			return pnI, true
		}
	}

	return pnI, false
}

func flattenLoadBalancer(endpoints []*rdb.Endpoint) (any, bool) {
	flat := []map[string]any(nil)

	for _, endpoint := range endpoints {
		if endpoint.LoadBalancer != nil {
			flat = append(flat, map[string]any{
				"endpoint_id": endpoint.ID,
				"ip":          types.FlattenIPPtr(endpoint.IP),
				"port":        int(endpoint.Port),
				"name":        endpoint.Name,
				"hostname":    types.FlattenStringPtr(endpoint.Hostname),
			})

			return flat, true
		}
	}

	return flat, false
}

// flattenPublicEndpoint flattens the public (load balancer) endpoint of an instance
func flattenPublicEndpoint(endpoints []*rdb.Endpoint) map[string]any {
	for _, endpoint := range endpoints {
		if endpoint.LoadBalancer != nil {
			return map[string]any{
				"hostname": types.FlattenStringPtr(endpoint.Hostname),
				"ip":       types.FlattenIPPtr(endpoint.IP),
				"port":     strconv.Itoa(int(endpoint.Port)),
			}
		}
	}

	return nil
}

func expandReadReplicaEndpointsSpecDirectAccess(data any) *rdb.ReadReplicaEndpointSpec {
	if data == nil || len(data.([]any)) == 0 {
		return nil
	}

	return &rdb.ReadReplicaEndpointSpec{
		DirectAccess: new(rdb.ReadReplicaEndpointSpecDirectAccess),
	}
}

// expandReadReplicaEndpointsSpecPrivateNetwork expand read-replica private network endpoints from schema to specs
func expandReadReplicaEndpointsSpecPrivateNetwork(data any, ipamConfig *bool, staticConfig *string) (*rdb.ReadReplicaEndpointSpec, diag.Diagnostics) {
	if data == nil || len(data.([]any)) == 0 {
		return nil, nil
	}
	// private_network is a list of size 1
	data = data.([]any)[0]

	rawEndpoint := data.(map[string]any)

	var diags diag.Diagnostics

	endpoint := &rdb.ReadReplicaEndpointSpec{
		PrivateNetwork: &rdb.ReadReplicaEndpointSpecPrivateNetwork{
			PrivateNetworkID: locality.ExpandID(rawEndpoint["private_network_id"]),
			IpamConfig:       &rdb.ReadReplicaEndpointSpecPrivateNetworkIpamConfig{},
		},
	}

	if staticConfig != nil {
		ipNet, err := types.ExpandIPNet(*staticConfig)
		if err != nil {
			return nil, append(diags, diag.FromErr(fmt.Errorf("failed to parse private_network service_ip (%s): %w", rawEndpoint["service_ip"], err))...)
		}

		endpoint.PrivateNetwork.ServiceIP = &ipNet
		endpoint.PrivateNetwork.IpamConfig = nil

		if ipamConfig != nil && !*ipamConfig {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Detail:   "`service_ip` field is set so `enable_ipam` field will be ignored",
			})
		}
	} else if ipamConfig == nil || !*ipamConfig {
		return nil, diag.FromErr(errors.New("at least one of `service_ip` or `enable_ipam` (set to true) must be set"))
	}

	return endpoint, diags
}

// flattenReadReplicaEndpoints flatten read-replica endpoints to directAccess and privateNetwork
func flattenReadReplicaEndpoints(endpoints []*rdb.Endpoint) (directAccess, privateNetwork any) {
	for _, endpoint := range endpoints {
		rawEndpoint := map[string]any{
			"endpoint_id": endpoint.ID,
			"ip":          types.FlattenIPPtr(endpoint.IP),
			"port":        int(endpoint.Port),
			"name":        endpoint.Name,
			"hostname":    types.FlattenStringPtr(endpoint.Hostname),
		}
		if endpoint.DirectAccess != nil {
			directAccess = rawEndpoint
		}

		if endpoint.PrivateNetwork != nil {
			fetchRegion, err := endpoint.PrivateNetwork.Zone.Region()
			if err != nil {
				return diag.FromErr(err), false
			}

			pnRegionalID := regional.NewIDString(fetchRegion, endpoint.PrivateNetwork.PrivateNetworkID)

			enableIpam := false
			if endpoint.PrivateNetwork.ProvisioningMode == rdb.EndpointPrivateNetworkDetailsProvisioningModeIpam {
				enableIpam = true
			}

			serviceIP, err := types.FlattenIPNet(endpoint.PrivateNetwork.ServiceIP)
			if err != nil {
				return nil, nil
			}

			rawEndpoint["private_network_id"] = pnRegionalID
			rawEndpoint["service_ip"] = serviceIP
			rawEndpoint["zone"] = endpoint.PrivateNetwork.Zone
			rawEndpoint["enable_ipam"] = enableIpam
			privateNetwork = rawEndpoint
		}
	}

	// direct_access and private_network are lists

	if directAccess != nil {
		directAccess = []any{directAccess}
	}

	if privateNetwork != nil {
		privateNetwork = []any{privateNetwork}
	}

	return directAccess, privateNetwork
}

func expandInstanceLogsPolicy(i any) *rdb.LogsPolicy {
	policyConfigRaw := i.([]any)
	for _, policyRaw := range policyConfigRaw {
		policy := policyRaw.(map[string]any)

		return &rdb.LogsPolicy{
			MaxAgeRetention:    types.ExpandUint32Ptr(policy["max_age_retention"]),
			TotalDiskRetention: types.ExpandSize(policy["total_disk_retention"]),
		}
	}

	return nil
}

func FlattenInstanceMaintenances(maintenances []*rdb.Maintenance) any {
	res := make([]map[string]any, 0, len(maintenances))
	for _, maintenance := range maintenances {
		res = append(res, map[string]any{
			"starts_at":     types.FlattenTime(maintenance.StartsAt),
			"stops_at":      types.FlattenTime(maintenance.StopsAt),
			"closed_at":     types.FlattenTime(maintenance.ClosedAt),
			"reason":        maintenance.Reason,
			"status":        string(maintenance.Status),
			"forced_at":     types.FlattenTime(maintenance.ForcedAt),
			"is_applicable": maintenance.IsApplicable,
		})
	}

	return res
}

func flattenInstanceLogsPolicy(policy *rdb.LogsPolicy) any {
	p := []map[string]any{}
	if policy != nil {
		p = append(p, map[string]any{
			"max_age_retention":    types.FlattenUint32Ptr(policy.MaxAgeRetention),
			"total_disk_retention": types.FlattenSize(policy.TotalDiskRetention),
		})
	} else {
		return nil
	}

	return p
}
