# METADATA
# title: "Network creates subnets automatically"
# custom:
#   id: iac.gcp.network-auto-subnets
#   severity: low
#   description: "Network creates subnets automatically. Auto mode creates a subnet in every region."
#   resolution: "Set auto_create_subnetworks = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.network_auto_subnets
import rego.v1

deny contains res if {
	input.type == "google_compute_network"
	vals := [v |
		c1 := input.attributes["auto_create_subnetworks"]
		v := c1
		v != null
	]
	not input.unknown_keys["auto_create_subnetworks"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Network creates subnets automatically"])}
}

deny contains res if {
	input.type == "google_compute_network"
	vals := [v |
		c1 := input.attributes["auto_create_subnetworks"]
		v := c1
		v != null
	]
	not input.unknown_keys["auto_create_subnetworks"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "Network creates subnets automatically"])}
}
