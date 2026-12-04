resource "google_sql_database_instance" "main" {
  settings {
    database_flags {
      name  = "contained database authentication"
      value = "off"
    }
  }
}
