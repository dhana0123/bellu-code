# METADATA
# title: "Snapshot uses a raw encryption key"
# custom:
#   id: iac.gcp.snapshot-raw-key
#   severity: high
#   description: "Snapshot uses a raw encryption key. Raw keys are stored in state files."
#   resolution: "Use a KMS key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:A1.2", "SOC2:CC6.1"]
package bellu.iac.gcp.snapshot_raw_key
import rego.v1

deny contains res if {
	input.type == "google_compute_snapshot"
	vals := [v |
		c1 := input.attributes["snapshot_encryption_key"]
		is_array(c1)
		some e2 in c1
		c3 := e2["raw_key"]
		v := c3
		v != null
	]
	count(vals) > 0
	res := {"msg": sprintf("%s: %s", [input.address, "Snapshot uses a raw encryption key"])}
}
