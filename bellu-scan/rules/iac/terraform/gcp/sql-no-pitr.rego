# METADATA
# title: "Cloud SQL point-in-time recovery is off"
# custom:
#   id: iac.gcp.sql-no-pitr
#   severity: low
#   description: "Cloud SQL point-in-time recovery is off. Data can only be restored to a backup time."
#   resolution: "Set point_in_time_recovery_enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.gcp.sql_no_pitr
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["settings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["backup_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["point_in_time_recovery_enabled"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL point-in-time recovery is off"])}
}
