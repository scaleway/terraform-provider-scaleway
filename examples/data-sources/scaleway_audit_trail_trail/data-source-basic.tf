# Retrieve the Audit Trail trail of an organization
data "scaleway_audit_trail_trail" "main" {
  organization_id = "11111111-1111-1111-1111-111111111111"
}
