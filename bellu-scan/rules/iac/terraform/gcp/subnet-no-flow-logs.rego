# METADATA
# title: "Subnet has no flow logs"
# custom:
#   id: iac.gcp.subnet-no-flow-logs
#   severity: low
#   description: "Subnet has no flow logs. Traffic cannot be reviewed."
#   resolution: "Add log_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.gcp.subnet_no_flow_logs
import rego.v1

deny contains res if {
	input.type == "google_compute_subnetwork"
	vals := [v |
		c1 := input.attributes["log_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["log_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Subnet has no flow logs"])}
}
