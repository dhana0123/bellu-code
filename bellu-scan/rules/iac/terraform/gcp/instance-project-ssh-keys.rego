# METADATA
# title: "Instance accepts project-wide SSH keys"
# custom:
#   id: iac.gcp.instance-project-ssh-keys
#   severity: medium
#   description: "Instance accepts project-wide SSH keys. Any project key can log in to the instance."
#   resolution: "Set metadata block-project-ssh-keys = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.gcp.instance_project_ssh_keys
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["block-project-ssh-keys"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance accepts project-wide SSH keys"])}
}

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["block-project-ssh-keys"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance accepts project-wide SSH keys"])}
}
