# METADATA
# title: "Cloud SQL enables contained database authentication"
# custom:
#   id: iac.gcp.sql-flag-contained-auth-on
#   severity: medium
#   description: "Cloud SQL enables contained database authentication. Users can authenticate without a server login."
#   resolution: "Set the contained database authentication flag to off."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.sql_flag_contained_auth_on
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	some s in input.attributes.settings
	some f in s.database_flags
	f.name == "contained database authentication"
	f.value == "on"
	res := {"msg": sprintf("%s: Cloud SQL enables contained database authentication", [input.address])}
}
