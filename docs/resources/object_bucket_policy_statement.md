---
subcategory: "Object Storage"
page_title: "Scaleway: scaleway_object_bucket_policy_statement"
---

# Resource: scaleway_object_bucket_policy_statement

The `scaleway_object_bucket_policy_statement` resource allows you to manage a single
statement of a bucket policy for [Scaleway Object storage][1].

Contrary to `scaleway_object_bucket_policy`, which manages the complete policy document,
this resource performs a read-modify-write operation on the bucket policy. It allows
different Terraform modules to declare their own statements on a shared bucket without
having to know the complete list of principals and permissions in advance.

~> **Important:** The `scaleway_object_bucket_policy` and `scaleway_object_bucket_policy_statement`
resources must not be used on the same bucket. `scaleway_object_bucket_policy` manages the
whole policy document and will overwrite the statements managed by
`scaleway_object_bucket_policy_statement`. Choose one of the two approaches for each bucket.

~> **Warning:** A bucket policy is authoritative for credentials that are not
Organization owners. If the credentials used by Terraform are not the Organization owner,
add a statement that explicitly grants them access. Otherwise, Terraform will lose the
ability to read and clean up the bucket after the policy is applied.

## Example Usage

### Grant read access to an application

```terraform
resource "scaleway_iam_application" "app1" {
  name = "app1"
}

resource "scaleway_object_bucket" "bucket1" {
  name = "bucket1"
}

resource "scaleway_object_bucket_policy_statement" "bucket1_app1" {
  bucket = scaleway_object_bucket.bucket1.id

  statement = jsonencode({
    Sid       = "app1_ro"
    Effect    = "Allow"
    Principal = { SCW = "application_id:${scaleway_iam_application.app1.id}" }
    Action    = ["s3:ListBucket", "s3:GetObject"]
    Resource = [
      scaleway_object_bucket.bucket1.name,
      "${scaleway_object_bucket.bucket1.name}/*",
    ]
  })
}
```

When the bucket does not have a policy yet, the first statement initializes it with the
`2023-04-17` version and an `Id` set to the bucket name.

### Grant read and write access to another application

```terraform
resource "scaleway_iam_application" "app2" {
  name = "app2"
}

resource "scaleway_object_bucket_policy_statement" "bucket1_app2" {
  bucket = scaleway_object_bucket.bucket1.id

  statement = jsonencode({
    Sid       = "app2_rw"
    Effect    = "Allow"
    Principal = { SCW = "application_id:${scaleway_iam_application.app2.id}" }
    Action    = ["s3:ListBucket", "s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
    Resource = [
      scaleway_object_bucket.bucket1.name,
      "${scaleway_object_bucket.bucket1.name}/*",
    ]
  })
}
```

### Managing statements from separate modules

Because each statement is managed independently, a consumer module can declare its own
access to an existing bucket:

```terraform
variable "bucket_id" {
  type = string
}

resource "scaleway_iam_application" "consumer" {
  name = "consumer"
}

resource "scaleway_object_bucket_policy_statement" "consumer" {
  bucket = var.bucket_id

  statement = jsonencode({
    Sid       = "consumer_ro"
    Effect    = "Allow"
    Principal = { SCW = "application_id:${scaleway_iam_application.consumer.id}" }
    Action    = ["s3:ListBucket", "s3:GetObject"]
    Resource  = ["*"]
  })
}
```

-> **Note:** The bucket policy API only exposes whole-document operations. This resource
reads the current policy, adds or replaces its statement, and writes the complete document
back. Operations on the same bucket are serialized within a single provider process.
Concurrent applies from distinct Terraform states can temporarily overwrite each other's
statements; applying the missing statement again converges to the expected policy.

-> **Note:** If the bucket policy already contains a statement with the same `Sid` and
equivalent content, the resource adopts the existing statement instead of writing a new one
and reports a warning. `Sid` values must be unique across all
`scaleway_object_bucket_policy_statement` resources attached to a bucket: if two resources
declare the same statement, they both manage it, and destroying one removes the statement
for the other.

## Argument Reference

The following arguments are supported:

- `bucket` - (Required, forces new resource) The name of the bucket, or its Terraform ID.

- `statement` - (Required) The policy statement document. This is a JSON formatted string.
  It must contain a non-empty `Sid`, which uniquely identifies the statement in the bucket policy.
  If a Sid ends with `@<UUID>`, this suffix is trimmed and the UUID is parsed as a project ID.
  Set the `project_id` argument explicitly if that UUID is not the bucket's project ID.
  Refer to the [dedicated documentation][2] for more information on bucket policy statements.

- `project_id` - (Defaults to [provider](../index.md#arguments-reference) `project_id`) The ID of the project the bucket is associated with.

- `region` - (Defaults to [provider](../index.md#arguments-reference) `region`) The region the bucket resides in.

~> **Important:** The `project_id` attribute has a particular behavior with s3 products because the s3 API is scoped by project.
If you are using a project different from the default one, you have to specify the `project_id` for every child resource of the bucket,
like bucket policy statements. Otherwise, Terraform will try to create the child resource with the default project ID and you will get a 403 error.

~> **Important:** The `scaleway_object_bucket_policy` and `scaleway_object_bucket_policy_statement`
resources must not be used on the same bucket. Since the bucket policy API only manages whole
policy documents, `scaleway_object_bucket_policy` would replace every statement managed by
`scaleway_object_bucket_policy_statement`.

## Attributes Reference

The `scaleway_object_bucket_policy_statement` resource exports certain attributes once the statement is retrieved. These attributes can be referenced in other parts of your Terraform configuration.

- `id` - The unique identifier of the statement, in the `{region}/{bucket}/{sid}` format.

~> **Important:** Object Storage bucket IDs are [regional](../guides/regions_and_zones.md#resource-ids), which means they are of the form `{region}/{name}`, e.g. `fr-par/bucket-name`

- `region` - (Computed) The Scaleway region this bucket resides in.

## Import

Bucket policy statements can be imported using the `{region}/{bucketName}/{sid}` identifier, as shown below:

```bash
terraform import scaleway_object_bucket_policy_statement.app1_ro fr-par/some-bucket/app1_ro
```

~> **Important:** The `project_id` attribute has a particular behavior with s3 products because the s3 API is scoped by project.
If you are using a project different from the default one, you have to specify the project ID at the end of the import command.

```bash
terraform import scaleway_object_bucket_policy_statement.app1_ro fr-par/some-bucket/app1_ro@xxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxx
```

<!--- Links, invisible in the final document --->

[1]: https://www.scaleway.com/en/docs/object-storage/
[2]: https://www.scaleway.com/en/docs/object-storage/api-cli/bucket-policy/
