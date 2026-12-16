# METADATA
# title: "Cloud SQL enables local_infile"
# custom:
#   id: iac.gcp.sql-flag-local-infile-on
#   severity: medium
#   description: "Cloud SQL enables local_infile. Clients can load local files into the server."
#   resolution: "Set the local_infile flag to off."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.sql_flag_local_infile_on
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	some s in input.attributes.settings
	some f in s.database_flags
	f.name == "local_infile"
	f.value == "on"
	res := {"msg": sprintf("%s: Cloud SQL enables local_infile", [input.address])}
}
