# METADATA
# title: "Instance boot disk uses a raw encryption key"
# custom:
#   id: iac.gcp.instance-raw-boot-disk-key
#   severity: high
#   description: "Instance boot disk uses a raw encryption key. Raw keys are stored in state files."
#   resolution: "Use a KMS key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_raw_boot_disk_key
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["boot_disk"]
		is_array(c1)
		some e2 in c1
		c3 := e2["disk_encryption_key_raw"]
		v := c3
		v != null
	]
	count(vals) > 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance boot disk uses a raw encryption key"])}
}
