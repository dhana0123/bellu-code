# METADATA
# title: "GKE shielded nodes are off"
# custom:
#   id: iac.gcp.gke-no-shielded-nodes
#   severity: medium
#   description: "GKE shielded nodes are off. Node boot integrity is not verified."
#   resolution: "Set enable_shielded_nodes = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_no_shielded_nodes
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["enable_shielded_nodes"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE shielded nodes are off"])}
}
