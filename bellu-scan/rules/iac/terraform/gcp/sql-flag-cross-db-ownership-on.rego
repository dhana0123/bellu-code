# METADATA
# title: "Cloud SQL enables cross-database ownership chaining"
# custom:
#   id: iac.gcp.sql-flag-cross-db-ownership-on
#   severity: medium
#   description: "Cloud SQL enables cross-database ownership chaining. Permissions leak between databases."
#   resolution: "Set the cross db ownership chaining flag to off."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.sql_flag_cross_db_ownership_on
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	some s in input.attributes.settings
	some f in s.database_flags
	f.name == "cross db ownership chaining"
	f.value == "on"
	res := {"msg": sprintf("%s: Cloud SQL enables cross-database ownership chaining", [input.address])}
}
