---
subcategory: "Audit Trail"
page_title: "Scaleway: scaleway_audit_trail_export_job"
---

# Resource: scaleway_audit_trail_export_job

Creates and manages an Audit Trail export job, which exports the Audit Trail events of an Organization to an Object Storage bucket.

The Audit Trail API cannot update an export job: changing any argument replaces it.

Refer to the Audit Trail [documentation](https://www.scaleway.com/en/docs/audit-trail/) and [API documentation](https://www.scaleway.com/en/developers/api/audit-trail/) for more information.



## Example Usage

```terraform
resource "scaleway_object_bucket" "audit" {
  name = "my-audit-trail-bucket"
}

resource "scaleway_audit_trail_export_job" "main" {
  name = "my-audit-trail-export"

  s3 = {
    bucket     = scaleway_object_bucket.audit.name
    region     = scaleway_object_bucket.audit.region
    project_id = scaleway_object_bucket.audit.project_id
    prefix     = "audit-trail"
  }
}
```



## Argument Reference

Changing any argument forces a new resource.

- `name` - (Required) The name of the export job.
- `s3` - (Required) The Object Storage bucket the Audit Trail events are exported to.
    - `bucket` - (Required) The name of the bucket.
    - `region` - (Optional) The [region](../guides/regions_and_zones.md#regions) of the bucket. Defaults to the region of the export job.
    - `prefix` - (Optional) The prefix of the exported objects in the bucket: segments of letters, digits, `.`, `_` and `-`, separated by `/`, without leading or trailing `/`.
    - `project_id` - (Optional) The ID of the Project the bucket belongs to.
- `tags` - (Optional) The tags of the export job. Omit the attribute rather than setting an empty list: `tags = []` is rejected.
- `organization_id` - (Optional) The ID of the Organization whose Audit Trail events are exported. Defaults to the Organization configured on the provider.
- `region` - (Optional) The [region](../guides/regions_and_zones.md#regions) of the export job. Defaults to the region configured on the provider.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the export job, in the `{region}/{id}` format.
- `srn` - The Scaleway Resource Name (SRN) of the export job.
- `created_at` - The date and time of the export job creation (RFC 3339 format).
- `last_run_at` - The date and time of the last run of the export job (RFC 3339 format).
- `last_status` - The status of the last run of the export job.
    - `code` - The status code of the last run (`success`, `failure` or `unknown_code`).
    - `message` - The status message of the last run.

## Import

Audit Trail export jobs can be imported using the `{region}/{id}` identifier, for an export job of the Organization configured on the provider:

```bash
terraform import scaleway_audit_trail_export_job.main fr-par/11111111-1111-1111-1111-111111111111
```

An export job of another Organization is imported using the `{region}/{organization_id}/{id}` identifier:

```bash
terraform import scaleway_audit_trail_export_job.main fr-par/22222222-2222-2222-2222-222222222222/11111111-1111-1111-1111-111111111111
```

With Terraform 1.12 or later, an `import` block can use the resource identity instead. `organization_id` is optional and defaults to the Organization configured on the provider:

```terraform
import {
  to = scaleway_audit_trail_export_job.main
  identity = {
    id              = "11111111-1111-1111-1111-111111111111"
    region          = "fr-par"
    organization_id = "22222222-2222-2222-2222-222222222222"
  }
}
```
