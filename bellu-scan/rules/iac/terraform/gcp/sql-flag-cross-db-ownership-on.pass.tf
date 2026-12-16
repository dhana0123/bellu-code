resource "google_sql_database_instance" "main" {
  settings {
    database_flags {
      name  = "cross db ownership chaining"
      value = "off"
    }
  }
}
