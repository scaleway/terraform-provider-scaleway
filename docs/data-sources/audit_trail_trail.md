---
subcategory: "Audit Trail"
page_title: "Scaleway: scaleway_audit_trail_trail"
---

# scaleway_audit_trail_trail

The [`scaleway_audit_trail_trail`](https://registry.terraform.io/providers/scaleway/scaleway/latest/docs/data-sources/audit_trail_trail) data source is used to retrieve the Audit Trail trail configuration of a Scaleway Organization, including the Cockpit destination to which Audit Trail events are pushed.

Refer to the Audit Trail [documentation](https://www.scaleway.com/en/docs/audit-trail/) and [API documentation](https://www.scaleway.com/en/developers/api/audit-trail/) for more information.



## Example Usage

```terraform
# Retrieve the Audit Trail trail of an organization
data "scaleway_audit_trail_trail" "main" {
  organization_id = "11111111-1111-1111-1111-111111111111"
}
```


## Argument Reference

- `organization_id` - (Optional. Defaults to [provider](../index.md#arguments-reference) `organization_id`) The organization ID the trail belongs to.
- `region` - (Optional) The [region](../guides/regions_and_zones.md#regions) you want to target. Defaults to the region specified in the [provider configuration](../index.md#arguments-reference).

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the trail, in the `{region}/{organization_id}` format.
- `cockpit` - The Cockpit destination of the Audit Trail events. `null` when Audit Trail forwarding is disabled. It contains:
    - `target_project_id` - The ID of the target project to which Audit Trail events are forwarded.
