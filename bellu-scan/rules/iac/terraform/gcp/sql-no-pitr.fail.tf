resource "google_sql_database_instance" "main" {
  settings {
    backup_configuration {
      point_in_time_recovery_enabled = false
    }
  }
}
