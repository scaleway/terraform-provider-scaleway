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
