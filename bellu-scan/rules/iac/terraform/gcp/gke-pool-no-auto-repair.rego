# METADATA
# title: "Node pool auto repair is off"
# custom:
#   id: iac.gcp.gke-pool-no-auto-repair
#   severity: low
#   description: "Node pool auto repair is off. Unhealthy nodes stay in service."
#   resolution: "Set management.auto_repair = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_pool_no_auto_repair
import rego.v1

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["management"]
		is_array(c1)
		some e2 in c1
		c3 := e2["auto_repair"]
		v := c3
		v != null
	]
	not input.unknown_keys["management"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool auto repair is off"])}
}

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["management"]
		is_array(c1)
		some e2 in c1
		c3 := e2["auto_repair"]
		v := c3
		v != null
	]
	not input.unknown_keys["management"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool auto repair is off"])}
}
