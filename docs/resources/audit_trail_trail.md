---
subcategory: "Audit Trail"
page_title: "Scaleway: scaleway_audit_trail_trail"
---

# Resource: scaleway_audit_trail_trail
Manages the Audit Trail trail of a Scaleway Organization. The trail defines where Audit Trail events are forwarded: when a `cockpit` destination is set, Audit Trail events are pushed to Cockpit in the targeted project; when the `cockpit` block is removed, Audit Trail forwarding is disabled.

Audit Trail is an Organization-level resource: a single trail exists per Organization. Refer to the Audit Trail [documentation](https://www.scaleway.com/en/docs/audit-trail/) and [API documentation](https://www.scaleway.com/en/developers/api/audit-trail/) for more information.



## Example Usage

```terraform
### Configure an Audit Trail trail with a Cockpit destination

resource "scaleway_audit_trail_trail" "main" {
  organization_id = "11111111-1111-1111-1111-111111111111"

  cockpit {
    target_project_id = "11111111-1111-1111-1111-111111111111"
  }
}
```



## Argument Reference

The following arguments are supported:

- `organization_id` - (Optional) The organization ID the trail belongs to. If not set, the default organization ID will be used.
- `region` - (Optional) The [region](../guides/regions_and_zones.md#regions) you want to target. Defaults to the region specified in the [provider configuration](../index.md#arguments-reference).
- `cockpit` - (Optional) The Cockpit destination of the Audit Trail events. When the block is set, Audit Trail events are pushed to Cockpit in the targeted project. When the block is removed, Audit Trail forwarding is disabled. It contains:
    - `target_project_id` - (Required) The ID of the target project to which Audit Trail events are forwarded.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the trail, in the `{region}/{organization_id}` format.
