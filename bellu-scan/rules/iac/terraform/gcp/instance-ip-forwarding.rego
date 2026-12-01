# METADATA
# title: "Compute instance can forward IP traffic"
# custom:
#   id: iac.gcp.instance-ip-forwarding
#   severity: medium
#   description: "Compute instance can forward IP traffic. The instance can route traffic between networks."
#   resolution: "Set can_ip_forward = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_ip_forwarding
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["can_ip_forward"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Compute instance can forward IP traffic"])}
}
