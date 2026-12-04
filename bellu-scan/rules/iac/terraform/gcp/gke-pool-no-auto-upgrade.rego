# METADATA
# title: "Node pool auto upgrade is off"
# custom:
#   id: iac.gcp.gke-pool-no-auto-upgrade
#   severity: low
#   description: "Node pool auto upgrade is off. Nodes miss security patches."
#   resolution: "Set management.auto_upgrade = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.gcp.gke_pool_no_auto_upgrade
import rego.v1

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["management"]
		is_array(c1)
		some e2 in c1
		c3 := e2["auto_upgrade"]
		v := c3
		v != null
	]
	not input.unknown_keys["management"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool auto upgrade is off"])}
}

deny contains res if {
	input.type == "google_container_node_pool"
	vals := [v |
		c1 := input.attributes["management"]
		is_array(c1)
		some e2 in c1
		c3 := e2["auto_upgrade"]
		v := c3
		v != null
	]
	not input.unknown_keys["management"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Node pool auto upgrade is off"])}
}
