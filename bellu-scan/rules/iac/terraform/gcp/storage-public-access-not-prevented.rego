# METADATA
# title: "Bucket does not enforce public access prevention"
# custom:
#   id: iac.gcp.storage-public-access-not-prevented
#   severity: medium
#   description: "Bucket does not enforce public access prevention. Objects can be made public."
#   resolution: "Set public_access_prevention = enforced."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.gcp.storage_public_access_not_prevented
import rego.v1

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["public_access_prevention"]
		v := c1
		v != null
	]
	not input.unknown_keys["public_access_prevention"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket does not enforce public access prevention"])}
}

deny contains res if {
	input.type == "google_storage_bucket"
	vals := [v |
		c1 := input.attributes["public_access_prevention"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"enforced"}
	res := {"msg": sprintf("%s: %s", [input.address, "Bucket does not enforce public access prevention"])}
}
