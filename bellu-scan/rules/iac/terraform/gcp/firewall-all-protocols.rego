# METADATA
# title: "Firewall rule allows every protocol"
# custom:
#   id: iac.gcp.firewall-all-protocols
#   severity: medium
#   description: "Firewall rule allows every protocol. Unneeded protocols widen the attack surface."
#   resolution: "List the protocols the workload needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.firewall_all_protocols
import rego.v1

deny contains res if {
	input.type == "google_compute_firewall"
	vals := [v |
		c1 := input.attributes["allow"]
		is_array(c1)
		some e2 in c1
		c3 := e2["protocol"]
		v := c3
		v != null
	]
	some v in vals
	v in {"all"}
	res := {"msg": sprintf("%s: %s", [input.address, "Firewall rule allows every protocol"])}
}
