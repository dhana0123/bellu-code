# METADATA
# title: "Instance template assigns a public IP"
# custom:
#   id: iac.gcp.template-public-ip
#   severity: medium
#   description: "Instance template assigns a public IP. Instances become reachable from the internet."
#   resolution: "Remove access_config."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.template_public_ip
import rego.v1

deny contains res if {
	input.type == "google_compute_instance_template"
	vals := [v |
		c1 := input.attributes["network_interface"]
		is_array(c1)
		some e2 in c1
		c3 := e2["access_config"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	count(vals) > 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance template assigns a public IP"])}
}
