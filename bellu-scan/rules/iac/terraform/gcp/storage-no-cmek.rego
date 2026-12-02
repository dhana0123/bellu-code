# METADATA
# title: "Bucket does not use a customer managed key"
# custom:
#   id: iac.gcp.storage-no-cmek
#   severity: low
#   description: "Bucket does not use a customer managed key. Objects use a Google-managed key."
#   resolution: "Add an encryption block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.gcp.storage_no_cmek
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["encryption"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["encryption"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket does not use a customer managed key"])}
}
