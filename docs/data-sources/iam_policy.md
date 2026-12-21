---
subcategory: "IAM"
page_title: "Scaleway: scaleway_iam_policy"
---

# scaleway_iam_policy

Use this data source to get information on an existing IAM policy based on its ID.
For more information refer to the [IAM API documentation](https://developers.scaleway.com/en/products/iam/api/).

## Example Usage

```terraform
# Get policy by id
data "scaleway_iam_policy" "find_by_id" {
  policy_id = "11111111-1111-1111-1111-111111111111"
}

# Get policy by name
data "scaleway_iam_policy" "find_by_name" {
  name = "my_policy"
}
```

## Argument Reference

- `name` - (Optional) The name of the IAM policy.
- `policy_id` - (Optional) The ID of the IAM policy.

  -> **Note** You must specify at least one: `name` and/or `policy_id`.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the IAM policy.
- `created_at` - The date and time of the creation of the policy.
- `updated_at` - The date and time of the last update of the policy.
- `editable` - Whether the policy is editable.
- `description` - The description of the IAM policy.
- `tags` - The tags associated with the IAM policy.
- `organization_id` - The ID of the organization the policy is associated with.
- `user_id` - ID of the user the policy is linked to
- `group_id` - ID of the group the policy is linked to
- `application_id` - ID of the application the policy is linked to
- `no_principal` - If the policy doesn't apply to a principal.
- `rule` - List of rules in the policy.
    - `organization_id` - ID of organization scoped to the rule.
    - `project_ids` - List of project IDs scoped to the rule.
    - `permission_set_names` - Names of permission sets bound to the rule.
    - `condition` - The condition of the rule.
    - `deny` - Select whether the rule should remove the permissions instead of granting them.
