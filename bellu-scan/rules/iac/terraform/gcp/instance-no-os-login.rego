# METADATA
# title: "Instance does not use OS Login"
# custom:
#   id: iac.gcp.instance-no-os-login
#   severity: medium
#   description: "Instance does not use OS Login. SSH keys are not tied to IAM identities."
#   resolution: "Set metadata enable-oslogin = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_no_os_login
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["enable-oslogin"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Instance does not use OS Login"])}
}

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["enable-oslogin"]
		v := c2
		v != null
	]
	not input.unknown_keys["metadata"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance does not use OS Login"])}
}
