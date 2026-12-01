# METADATA
# title: "Instance enables the serial port"
# custom:
#   id: iac.gcp.instance-serial-port
#   severity: medium
#   description: "Instance enables the serial port. The serial console bypasses network controls."
#   resolution: "Remove metadata serial-port-enable."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.gcp.instance_serial_port
import rego.v1

deny contains res if {
	input.type == "google_compute_instance"
	vals := [v |
		c1 := input.attributes["metadata"]
		c2 := c1["serial-port-enable"]
		v := c2
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Instance enables the serial port"])}
}
