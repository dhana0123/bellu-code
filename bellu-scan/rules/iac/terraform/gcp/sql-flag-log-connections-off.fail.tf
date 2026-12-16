resource "google_sql_database_instance" "main" {
  settings {
    database_flags {
      name  = "log_connections"
      value = "off"
    }
  }
}
