### Configure an Audit Trail trail with a Cockpit destination

resource "scaleway_audit_trail_trail" "main" {
  organization_id = "11111111-1111-1111-1111-111111111111"

  cockpit = {
    target_project_id = "11111111-1111-1111-1111-111111111111"
  }
}
