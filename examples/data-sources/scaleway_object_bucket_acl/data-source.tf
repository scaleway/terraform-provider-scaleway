# Get the ACL of an Object Storage bucket
data "scaleway_object_bucket_acl" "main" {
  bucket = scaleway_object_bucket.main.id
}
