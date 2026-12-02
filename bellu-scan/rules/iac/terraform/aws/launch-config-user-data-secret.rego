# METADATA
# title: "Launch configuration user data contains an AWS secret key"
# custom:
#   id: iac.aws.launch-config-user-data-secret
#   severity: high
#   description: "Launch configuration user data contains an AWS secret key. User data is readable from the instance metadata and the console."
#   resolution: "Use an instance profile."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.launch_config_user_data_secret
import rego.v1

deny contains res if {
	input.type == "aws_launch_configuration"
	vals := [v |
		c1 := input.attributes["user_data"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`AWS_SECRET_ACCESS_KEY\s*=`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "Launch configuration user data contains an AWS secret key"])}
}
