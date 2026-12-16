# METADATA
# title: "Disk does not use a customer managed key"
# custom:
#   id: iac.gcp.disk-no-cmek
#   severity: low
#   description: "Disk does not use a customer managed key. The disk uses a Google-managed key."
#   resolution: "Set disk_encryption_key.kms_key_self_link."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.gcp.disk_no_cmek
import rego.v1

deny contains res if {
	input.type == "google_compute_disk"
	vals := [v |
		c1 := input.attributes["disk_encryption_key"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["disk_encryption_key"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Disk does not use a customer managed key"])}
}
