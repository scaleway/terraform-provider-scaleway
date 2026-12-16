### Example Clone

resource "scaleway_rdb_instance" "source" {
  name           = "test-rdb-source"
  node_type      = "DB-DEV-S"
  engine         = "PostgreSQL-15"
  is_ha_cluster  = false
  disable_backup = true
  user_name      = "my_initial_user"
  password       = "thiZ_is_v&ry_s3cret"
}

resource "scaleway_rdb_instance" "clone" {
  name       = "test-rdb-clone"
  node_type  = "DB-DEV-M"
  clone_from = scaleway_rdb_instance.source.id

  # Align with source (or set explicitly) — volume_type defaults to lssd in the schema
  volume_type = "lssd"

  # Optional same-apply overrides:
  # is_ha_cluster  = false
  # disable_backup = true

  # Keep the public endpoint provisioned by CloneInstance
  public_exposition = true
}
