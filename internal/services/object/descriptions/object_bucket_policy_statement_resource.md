The `scaleway_object_bucket_policy_statement` resource allows you to manage a single
statement of a bucket policy for [Scaleway Object storage][1].

This resource performs a read-modify-write operation on the bucket policy, which makes
it possible to declare statements from different Terraform modules without having to
know the complete policy document in advance.

~> **Important:** Do not use `scaleway_object_bucket_policy` and
`scaleway_object_bucket_policy_statement` on the same bucket. The former manages the
whole policy document and will overwrite statements managed by the latter. Choose one
of the two approaches for each bucket.
