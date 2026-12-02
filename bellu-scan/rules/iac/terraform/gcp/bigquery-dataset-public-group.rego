# METADATA
# title: "BigQuery dataset is open to all authenticated users"
# custom:
#   id: iac.gcp.bigquery-dataset-public-group
#   severity: high
#   description: "BigQuery dataset is open to all authenticated users. Any Google account can read the data."
#   resolution: "Name specific groups."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.gcp.bigquery_dataset_public_group
import rego.v1

deny contains res if {
	input.type == "google_bigquery_dataset"
	vals := [v |
		c1 := input.attributes["access"]
		is_array(c1)
		some e2 in c1
		c3 := e2["special_group"]
		v := c3
		v != null
	]
	some v in vals
	v in {"allAuthenticatedUsers"}
	res := {"msg": sprintf("%s: %s", [input.address, "BigQuery dataset is open to all authenticated users"])}
}
