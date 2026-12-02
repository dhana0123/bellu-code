# METADATA
# title: "Cloud SQL has no deletion protection"
# custom:
#   id: iac.gcp.sql-no-deletion-protection
#   severity: low
#   description: "Cloud SQL has no deletion protection. The instance can be deleted by one API call."
#   resolution: "Set deletion_protection = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.gcp.sql_no_deletion_protection
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["deletion_protection"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL has no deletion protection"])}
}

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["deletion_protection"]
		v := c1
		v != null
	]
	not input.unknown_keys["deletion_protection"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL has no deletion protection"])}
}
