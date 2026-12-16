# METADATA
# title: "Cloud SQL does not log disconnections"
# custom:
#   id: iac.gcp.sql-flag-log-disconnections-off
#   severity: low
#   description: "Cloud SQL does not log disconnections. The flag weakens logging or access control."
#   resolution: "Set the log_disconnections flag to on."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.gcp.sql_flag_log_disconnections_off
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	some s in input.attributes.settings
	some f in s.database_flags
	f.name == "log_disconnections"
	f.value == "off"
	res := {"msg": sprintf("%s: Cloud SQL does not log disconnections", [input.address])}
}
