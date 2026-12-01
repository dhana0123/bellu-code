# METADATA
# title: "GKE has no master authorized networks"
# custom:
#   id: iac.gcp.gke-no-authorized-networks
#   severity: medium
#   description: "GKE has no master authorized networks. Any address can reach the API server."
#   resolution: "Add master_authorized_networks_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_no_authorized_networks
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["master_authorized_networks_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["master_authorized_networks_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE has no master authorized networks"])}
}
