# METADATA
# title: "Lambda permission allows any principal"
# custom:
#   id: iac.aws.lambda-permission-any-principal
#   severity: high
#   description: "Lambda permission allows any principal. Anyone can invoke the function."
#   resolution: "Name the calling service or account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.aws.lambda_permission_any_principal
import rego.v1

deny contains res if {
	input.type == "aws_lambda_permission"
	vals := [v |
		c1 := input.attributes["principal"]
		v := c1
		v != null
	]
	some v in vals
	v in {"*"}
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda permission allows any principal"])}
}
