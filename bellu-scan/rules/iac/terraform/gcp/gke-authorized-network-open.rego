# METADATA
# title: "GKE API server is open to all addresses"
# custom:
#   id: iac.gcp.gke-authorized-network-open
#   severity: high
#   description: "GKE API server is open to all addresses. Anyone can reach the API server."
#   resolution: "Restrict cidr_block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_authorized_network_open
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["master_authorized_networks_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["cidr_blocks"]
		is_array(c3)
		some e4 in c3
		c5 := e4["cidr_block"]
		v := c5
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "GKE API server is open to all addresses"])}
}
