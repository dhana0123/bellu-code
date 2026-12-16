resource "google_sql_database_instance" "main" {
  settings {
    ip_configuration {
      require_ssl = false
    }
  }
}
