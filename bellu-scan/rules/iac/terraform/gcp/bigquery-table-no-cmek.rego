# METADATA
# title: "BigQuery table has no customer managed key"
# custom:
#   id: iac.gcp.bigquery-table-no-cmek
#   severity: low
#   description: "BigQuery table has no customer managed key. Data uses a Google-managed key."
#   resolution: "Add encryption_configuration."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.gcp.bigquery_table_no_cmek
import rego.v1

deny contains res if {
	input.type == "google_bigquery_table"
	vals := [v |
		c1 := input.attributes["encryption_configuration"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["encryption_configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "BigQuery table has no customer managed key"])}
}
