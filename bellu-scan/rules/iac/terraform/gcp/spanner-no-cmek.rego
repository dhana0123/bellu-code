# METADATA
# title: "Spanner database has no customer managed key"
# custom:
#   id: iac.gcp.spanner-no-cmek
#   severity: low
#   description: "Spanner database has no customer managed key. Data uses a Google-managed key."
#   resolution: "Add encryption_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.gcp.spanner_no_cmek
import rego.v1

deny contains res if {
	input.type == "google_spanner_database"
	vals := [v |
		c1 := input.attributes["encryption_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["encryption_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Spanner database has no customer managed key"])}
}
