# METADATA
# title: "Cloud SQL backups are off"
# custom:
#   id: iac.gcp.sql-no-backups
#   severity: medium
#   description: "Cloud SQL backups are off. Data cannot be restored."
#   resolution: "Set backup_configuration.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.gcp.sql_no_backups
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
		c5 := e4["enabled"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL backups are off"])}
}

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["settings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["backup_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["enabled"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL backups are off"])}
}
