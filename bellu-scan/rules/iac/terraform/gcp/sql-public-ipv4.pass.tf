resource "google_sql_database_instance" "main" {
  settings {
    ip_configuration {
      ipv4_enabled = false
    }
  }
}
