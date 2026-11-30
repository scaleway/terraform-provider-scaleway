package instance

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	instanceV2 "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/instancehelpers"
)

// expandServerPrivateNICID returns the zone (empty when absent) and the private NIC ID
// of a private_nic_ids element. It accepts "{id}", "{zone}/{id}" and the
// scaleway_instance_private_nic ID format "{zone}/{server_id}/{id}", where server_id may be empty.
func expandServerPrivateNICID(raw string) (zone string, id string) {
	parts := strings.Split(raw, "/")
	if len(parts) == 1 {
		return "", parts[0]
	}

	return parts[0], parts[len(parts)-1]
}

// expandServerPrivateNICIDs returns the private NIC IDs of a private_nic_ids value, in order.
func expandServerPrivateNICIDs(raw any) []string {
	list, _ := raw.([]any)
	ids := make([]string, 0, len(list))

	for _, item := range list {
		s, _ := item.(string)
		if s == "" {
			continue
		}

		_, id := expandServerPrivateNICID(s)
		ids = append(ids, id)
	}

	return ids
}

// diffServerPrivateNICIDs compares two private_nic_ids values by private NIC ID.
// Elements present in both are left untouched, whatever their position.
func diffServerPrivateNICIDs(oldRaw, newRaw any) (toDetach, toAttach []string) {
	oldIDs := expandServerPrivateNICIDs(oldRaw)
	newIDs := expandServerPrivateNICIDs(newRaw)

	oldSet := make(map[string]struct{}, len(oldIDs))
	for _, id := range oldIDs {
		oldSet[id] = struct{}{}
	}

	newSet := make(map[string]struct{}, len(newIDs))
	for _, id := range newIDs {
		newSet[id] = struct{}{}
	}

	for _, id := range oldIDs {
		if _, ok := newSet[id]; !ok {
			toDetach = append(toDetach, id)
		}
	}

	for _, id := range newIDs {
		if _, ok := oldSet[id]; !ok {
			toAttach = append(toAttach, id)
		}
	}

	return toDetach, toAttach
}

// flattenServerPrivateNICIDs keeps the elements of the current private_nic_ids value
// whose private NIC is attached to the server, in their original form and order.
func flattenServerPrivateNICIDs(raw any, attached map[string]struct{}) []string {
	list, _ := raw.([]any)
	res := make([]string, 0, len(list))

	for _, item := range list {
		s, _ := item.(string)
		if s == "" {
			continue
		}

		_, id := expandServerPrivateNICID(s)
		if _, ok := attached[id]; ok {
			res = append(res, s)
		}
	}

	return res
}

// attachedServerPrivateNICs returns the IDs of the private NICs of a private_nic_ids value
// that are attached to the server. A private NIC that no longer exists is not attached.
func attachedServerPrivateNICs(ctx context.Context, apiV2 *instanceV2.API, zone scw.Zone, serverID string, raw any) (map[string]struct{}, error) {
	attached := make(map[string]struct{})

	for _, id := range expandServerPrivateNICIDs(raw) {
		pnic, err := apiV2.GetPrivateNetworkInterface(&instanceV2.GetPrivateNetworkInterfaceRequest{
			Zone:                      zone,
			PrivateNetworkInterfaceID: id,
		}, scw.WithContext(ctx))
		if err != nil {
			if httperrors.Is404(err) {
				continue
			}

			return nil, fmt.Errorf("private NIC %s: %w", id, err)
		}

		if pnic.ServerID == serverID {
			attached[id] = struct{}{}
		}
	}

	return attached, nil
}

// validateServerPrivateNICZones checks that every private_nic_ids element is in the server zone.
func validateServerPrivateNICZones(raw any, zone scw.Zone) error {
	list, _ := raw.([]any)
	for _, item := range list {
		s, _ := item.(string)

		nicZone, _ := expandServerPrivateNICID(s)
		if nicZone != "" && nicZone != zone.String() {
			return fmt.Errorf("private NIC %s is in zone %s, the server is in zone %s", s, nicZone, zone)
		}
	}

	return nil
}

// checkServerPrivateNICProject returns an error when the private NIC is not in the server project:
// the API refuses to attach it ("are not in the same project").
func checkServerPrivateNICProject(pnic *instanceV2.PrivateNetworkInterface, projectID string) error {
	if projectID == "" || pnic.ProjectID == projectID {
		return nil
	}

	return fmt.Errorf("private NIC %s is in project %s, the server is in project %s: set project_id on the private NIC to the server project",
		pnic.ID, pnic.ProjectID, projectID)
}

// checkServerPrivateNICProjects checks, before the server is created, that the private NICs
// can be attached to it, so that a project mismatch fails without leaving a stopped server behind.
func checkServerPrivateNICProjects(ctx context.Context, apiV2 *instanceV2.API, zone scw.Zone, projectID string, ids []string, timeout time.Duration) error {
	for _, id := range ids {
		pnic, err := waitForPrivateNIC(ctx, apiV2, zone, id, timeout)
		if err != nil {
			return fmt.Errorf("private NIC %s: %w", id, err)
		}

		err = checkServerPrivateNICProject(pnic, projectID)
		if err != nil {
			return err
		}
	}

	return nil
}

// checkServerPrivateNICsBeforeCreate validates the private_nic_ids zones and projects
// against the server about to be created. The project is the one CreateServer uses:
// project_id, or the provider default project.
func checkServerPrivateNICsBeforeCreate(ctx context.Context, d *schema.ResourceData, m any, api *instancehelpers.BlockAndInstanceAPI, zone scw.Zone) error {
	raw, ok := d.GetOk("private_nic_ids")
	if !ok {
		return nil
	}

	err := validateServerPrivateNICZones(raw, zone)
	if err != nil {
		return err
	}

	projectID, _, err := meta.ExtractProjectID(d, m)
	if err != nil {
		// No project known before creation: the check after creation, in attachServerPrivateNICs, applies.
		return nil //nolint:nilerr
	}

	return checkServerPrivateNICProjects(ctx, api.InstanceV2API, zone, projectID, expandServerPrivateNICIDs(raw), d.Timeout(schema.TimeoutCreate))
}

// attachServerPrivateNICs attaches existing private NICs to a server, in order.
// A private NIC already attached to the server is left as is.
func attachServerPrivateNICs(ctx context.Context, apiV2 *instanceV2.API, apiV1 *instance.API, zone scw.Zone, serverID, projectID string, ids []string, timeout time.Duration) error {
	for _, id := range ids {
		pnic, err := waitForPrivateNIC(ctx, apiV2, zone, id, timeout)
		if err != nil {
			return fmt.Errorf("private NIC %s: %w", id, err)
		}

		err = checkServerPrivateNICProject(pnic, projectID)
		if err != nil {
			return err
		}

		switch pnic.ServerID {
		case serverID:
			continue
		case "":
		default:
			return fmt.Errorf("private NIC %s is attached to server %s, it must be detached before being listed in private_nic_ids", id, pnic.ServerID)
		}

		_, err = apiV2.AttachServerPrivateNetworkInterface(&instanceV2.AttachServerPrivateNetworkInterfaceRequest{
			Zone:                      zone,
			ServerID:                  serverID,
			PrivateNetworkInterfaceID: id,
		}, scw.WithContext(ctx))
		if err != nil {
			return fmt.Errorf("attaching private NIC %s: %w", id, err)
		}

		pnic, err = waitForPrivateNIC(ctx, apiV2, zone, id, timeout)
		if err != nil {
			return fmt.Errorf("private NIC %s: %w", id, err)
		}

		if pnic.Status != instanceV2.PrivateNetworkInterfaceStatusAvailable || pnic.ServerID != serverID {
			return fmt.Errorf("private NIC %s is in status %s attached to server %q, expected %s attached to server %q",
				id, pnic.Status, pnic.ServerID, instanceV2.PrivateNetworkInterfaceStatusAvailable, serverID)
		}

		err = waitForMACAddress(ctx, apiV1, zone, serverID, id, timeout)
		if err != nil {
			return fmt.Errorf("private NIC %s: %w", id, err)
		}
	}

	return nil
}

// detachServerPrivateNICs detaches private NICs from a server without deleting them.
// A private NIC that no longer exists or is not attached to the server is skipped.
func detachServerPrivateNICs(ctx context.Context, apiV2 *instanceV2.API, zone scw.Zone, serverID string, ids []string, timeout time.Duration) error {
	for _, id := range ids {
		pnic, err := waitForPrivateNIC(ctx, apiV2, zone, id, timeout)
		if err != nil {
			if httperrors.Is404(err) {
				continue
			}

			return fmt.Errorf("private NIC %s: %w", id, err)
		}

		if pnic.ServerID != serverID {
			continue
		}

		_, err = apiV2.DetachServerPrivateNetworkInterface(&instanceV2.DetachServerPrivateNetworkInterfaceRequest{
			Zone:                      zone,
			ServerID:                  serverID,
			PrivateNetworkInterfaceID: id,
		}, scw.WithContext(ctx))
		if err != nil {
			if httperrors.Is404(err) {
				continue
			}

			return fmt.Errorf("detaching private NIC %s: %w", id, err)
		}

		_, err = waitForPrivateNIC(ctx, apiV2, zone, id, timeout)
		if err != nil && !httperrors.Is404(err) {
			return fmt.Errorf("private NIC %s: %w", id, err)
		}
	}

	return nil
}

// updateServerPrivateNICIDs applies a private_nic_ids change on an existing server:
// removed private NICs are detached, added ones are attached.
// On failure, the state keeps the previous list: the next Read drops the private NICs
// that are no longer attached, and the next plan retries the remaining changes.
// Without it, SDKv2 stores the planned list, and a private NIC that failed to detach
// would stay attached without appearing in the state, then be deleted with the server.
func updateServerPrivateNICIDs(ctx context.Context, d *schema.ResourceData, api *instancehelpers.BlockAndInstanceAPI, zone scw.Zone, serverID string) error {
	o, n := d.GetChange("private_nic_ids")

	err := validateServerPrivateNICZones(n, zone)
	if err != nil {
		return err
	}

	toDetach, toAttach := diffServerPrivateNICIDs(o, n)
	timeout := d.Timeout(schema.TimeoutUpdate)

	_, err = waitForServer(ctx, api.API, zone, serverID, timeout)
	if err == nil {
		err = detachServerPrivateNICs(ctx, api.InstanceV2API, zone, serverID, toDetach, timeout)
	}

	if err == nil {
		projectID, _ := d.Get("project_id").(string)
		err = attachServerPrivateNICs(ctx, api.InstanceV2API, api.API, zone, serverID, projectID, toAttach, timeout)
	}

	if err != nil {
		_ = d.Set("private_nic_ids", o)

		return err
	}

	return nil
}

// detachServerPrivateNICsBeforeDelete detaches the private NICs listed in private_nic_ids
// before the server is terminated: termination deletes the private NICs still attached.
func detachServerPrivateNICsBeforeDelete(ctx context.Context, api *instancehelpers.BlockAndInstanceAPI, zone scw.Zone, serverID string, ids []string, timeout time.Duration) error {
	_, err := waitForServer(ctx, api.API, zone, serverID, timeout)
	if err != nil {
		if httperrors.Is404(err) {
			return nil
		}

		return err
	}

	return detachServerPrivateNICs(ctx, api.InstanceV2API, zone, serverID, ids, timeout)
}
