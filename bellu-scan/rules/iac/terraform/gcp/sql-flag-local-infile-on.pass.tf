resource "google_sql_database_instance" "main" {
  settings {
    database_flags {
      name  = "local_infile"
      value = "off"
    }
  }
}
