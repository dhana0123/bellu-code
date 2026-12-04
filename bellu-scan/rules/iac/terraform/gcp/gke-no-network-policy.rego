# METADATA
# title: "GKE network policy is off"
# custom:
#   id: iac.gcp.gke-no-network-policy
#   severity: medium
#   description: "GKE network policy is off. Pods can talk to every other pod."
#   resolution: "Set network_policy.enabled = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_no_network_policy
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["network_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["network_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE network policy is off"])}
}

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["network_policy"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enabled"]
		v := c3
		v != null
	]
	not input.unknown_keys["network_policy"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE network policy is off"])}
}
