---
subcategory: "Object Storage"
page_title: "Scaleway: scaleway_object_bucket_policy_statement"
---

# scaleway_object_bucket_policy_statement

The `scaleway_object_bucket_policy_statement` data source retrieves a single statement from
the bucket policy of an Object Storage bucket.

Refer to the Object Storage [documentation](https://www.scaleway.com/en/docs/object-storage/api-cli/bucket-policy/) for more information.

## Retrieve a statement from a bucket policy

The following command allows you to retrieve a statement by its bucket and Sid.

```terraform
data "scaleway_object_bucket_policy_statement" "app1_ro" {
  bucket = "bucket.test.com"
  sid    = "app1_ro"
}
```

## Argument Reference

This section lists the arguments that you can provide to the `scaleway_object_bucket_policy_statement` data source.

- `bucket` - (Required) The name of the bucket, or its regional ID.
- `sid` - (Required) The Sid of the statement to retrieve.
- `region` - (Defaults to [provider](../index.md#arguments-reference) `region`) The [region](../guides/regions_and_zones.md#zones) in which the Object Storage exists.
- `project_id` - (Defaults to [provider](../index.md#arguments-reference) `project_id`) The ID of the project with which the bucket is associated.

~> **Important:** The `project_id` attribute has a particular behavior with s3 products, because the s3 API is scoped by project.
If you are using a project different from the default one, you have to specify the `project_id` for every child resource of the bucket,
like bucket policies. Otherwise, Terraform will try to read the statement with the default project ID and you will get a 403 error.

For more information on Object Storage and Scaleway Projects, refer to the [dedicated documentation](https://www.scaleway.com/en/docs/iam/api-cli/using-api-key-object-storage/).

## Attributes Reference

The `scaleway_object_bucket_policy_statement` data source exports certain attributes once the statement is retrieved.

In addition to all above arguments, the following attributes are exported:

- `id` - The regional ID of the statement, in the `{region}/{bucket}/{sid}` format.
- `statement` - The policy statement document, as a JSON formatted string.

<!--- Links, invisible in the final document --->

[1]: https://www.scaleway.com/en/docs/object-storage/
[2]: https://www.scaleway.com/en/docs/object-storage/api-cli/bucket-policy/
