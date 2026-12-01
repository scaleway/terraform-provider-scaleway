---
subcategory: "Object Storage"
page_title: "Scaleway: scaleway_object_bucket_acl"
description: |-
  Get information about a bucket ACL.
---

# scaleway_object_bucket_acl

The `scaleway_object_bucket_acl` data source is used to retrieve the Access Control List (ACL) of an [Scaleway Object storage](https://www.scaleway.com/en/docs/object-storage/) bucket.


Refer to the Object Storage [documentation](https://www.scaleway.com/en/docs/object-storage/) for more information.



## Example Usage

```terraform
# Get the ACL of an Object Storage bucket
data "scaleway_object_bucket_acl" "main" {
  bucket = scaleway_object_bucket.main.id
}
```




## Arguments Reference

This section lists the arguments that you can provide to the `scaleway_object_bucket_acl` data source to retrieve the desired bucket ACL. Each argument has a specific purpose:

- `bucket` - (Required) The name or the regional ID of the bucket.

- `region` - (Defaults to [provider](../index.md#arguments-reference) `region`) The [region](../guides/regions_and_zones.md#zones) in which the Object Storage bucket exists.

- `project_id` - (Defaults to [provider](../index.md#arguments-reference) `project_id`) The ID of the project the bucket is associated with.

- `expected_bucket_owner` - (Optional) The project ID of the expected bucket owner.

~> **Important:** The `project_id` attribute has a particular behavior with s3 products, because the s3 API is scoped by project.
If you are using a project different from the default one, you have to specify the `project_id` for every child resource of the bucket,
like the bucket ACL. Otherwise, Terraform will try to create the child resource with the default project ID and you will get a 403 error.

For more information on Object Storage and Scaleway Projects, refer to the [dedicated documentation](https://www.scaleway.com/en/docs/iam/api-cli/using-api-key-object-storage/).

## Attributes Reference

The `scaleway_object_bucket_acl` data source exports certain attributes once the bucket ACL information is retrieved. These attributes can be referenced in other parts of your Terraform configuration.

In addition to all above arguments, the following attributes are exported:

- `id` - The regional ID of the bucket ACL, in the `{region}/{bucket}` format.

- `access_control_policy` - (List of Object) A configuration block that sets the ACL permissions for an object per grantee.
    - `grant` - (Set of Object) A configuration block that grants permissions to a grantee.
        - `grantee` - (List of Object) Configuration block for the project being granted permissions.
            - `display_name` - (String) Display name of the grantee to grant access to.
            - `uri` - (String) The uri of the grantee if the permissions are granted to a predefined group.
            - `id` - (String) The project ID owner of the grantee.
            - `type` - (String) Type of grantee. Valid values: `CanonicalUser`, `Group`
        - `permission` - (String) Logging permissions assigned to the grantee for the bucket.
    - `owner` - (List of Object) Configuration block of the bucket project owner's display organization ID.
        - `display_name` - (String) The project ID of the grantee.
        - `id` - (String) The display ID of the project.

<!--- Links, invisible in the final document --->
