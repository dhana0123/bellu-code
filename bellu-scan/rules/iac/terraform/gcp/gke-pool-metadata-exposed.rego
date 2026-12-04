# METADATA
# title: "Node pool exposes the full metadata server"
# custom:
#   id: iac.gcp.gke-pool-metadata-exposed
#   severity: medium
#   description: "Node pool exposes the full metadata server. Pods can read node credentials."
#   resolution: "Set workload_metadata_config.mode = GKE_METADATA."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_pool_metadata_exposed
import rego.v1

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["node_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["workload_metadata_config"]
		is_array(c3)
		some e4 in c3
		c5 := e4["mode"]
		v := c5
		v != null
	]
	some v in vals
	v in {"GCE_METADATA"}
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool exposes the full metadata server"])}
}
