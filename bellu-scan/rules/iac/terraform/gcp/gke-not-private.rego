# METADATA
# title: "GKE nodes are not private"
# custom:
#   id: iac.gcp.gke-not-private
#   severity: medium
#   description: "GKE nodes are not private. Nodes get public IPs."
#   resolution: "Add private_cluster_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_not_private
import rego.v1

deny contains res if {
	input.type == "google_container_cluster"
	vals := [v |
		c1 := input.attributes["private_cluster_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["private_cluster_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "GKE nodes are not private"])}
}
