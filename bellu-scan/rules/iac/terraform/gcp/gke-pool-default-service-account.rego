# METADATA
# title: "Node pool uses the default service account"
# custom:
#   id: iac.gcp.gke-pool-default-service-account
#   severity: medium
#   description: "Node pool uses the default service account. The default account has the editor role."
#   resolution: "Set node_config.service_account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.gke_pool_default_service_account
import rego.v1

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["node_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["service_account"]
		v := c3
		v != null
	]
	not input.unknown_keys["node_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool uses the default service account"])}
}
