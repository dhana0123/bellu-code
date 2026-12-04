resource "google_sql_database_instance" "main" {
  settings {
    backup_configuration {
      enabled = false
    }
  }
}
