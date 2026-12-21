---
subcategory: "Audit Trail"
page_title: "Scaleway: scaleway_audit_trail_trail"
---

# Resource: scaleway_audit_trail_trail
Manages the Audit Trail trail of a Scaleway Organization. The trail defines the Cockpit destination to which Audit Trail events are forwarded.

Audit Trail is an Organization-level resource: a single trail exists per Organization. Refer to the Audit Trail [documentation](https://www.scaleway.com/en/docs/audit-trail/) and [API documentation](https://www.scaleway.com/en/developers/api/audit-trail/) for more information.

Destroying this resource only removes the `cockpit` destination through an update, which disables the forwarding of Audit Trail events (the trail itself remains in the Organization).



## Example Usage

```terraform
### Configure an Audit Trail trail with a Cockpit destination

resource "scaleway_audit_trail_trail" "main" {
  organization_id = "11111111-1111-1111-1111-111111111111"

  cockpit = {
    target_project_id = "11111111-1111-1111-1111-111111111111"
  }
}
```



## Argument Reference

The following arguments are supported:

- `organization_id` - (Optional) The organization ID. If not provided, the default organization configured in the provider is used.
- `region` - (Optional) The [region](../guides/regions_and_zones.md#regions) you want to target. The trail is an organization-level resource and is not scoped to a region, this attribute only selects the API endpoint. Defaults to the region specified in the [provider configuration](../index.md#arguments-reference).
- `cockpit` - (Required) The Cockpit destination of the Audit Trail events. Audit Trail events are pushed to Cockpit in the targeted project. It contains:
    - `target_project_id` - (Required) The ID of the target project to which Audit Trail events are forwarded.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the trail, in the `{region}/{organization_id}` format.

## Import

The trail can be imported using the `{region}/{organization_id}` identifier, e.g.

```bash
terraform import scaleway_audit_trail_trail.main fr-par/11111111-1111-1111-1111-111111111111
```
