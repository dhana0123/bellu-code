# METADATA
# title: "Instance template allows IP forwarding"
# custom:
#   id: iac.gcp.template-ip-forwarding
#   severity: medium
#   description: "Instance template allows IP forwarding. Instances can route traffic."
#   resolution: "Set can_ip_forward = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.template_ip_forwarding
import rego.v1

deny contains res if {
	input.type == "google_compute_instance_template"
	vals := [v |
		c1 := input.attributes["can_ip_forward"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance template allows IP forwarding"])}
}
