# METADATA
# title: "Lambda permission allows any principal"
# custom:
#   id: iac.cfn.lambda-permission-any-principal
#   severity: high
#   description: "Lambda permission allows any principal. Any account or caller can invoke the function."
#   resolution: "Name the service or account that may invoke it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
package bellu.iac.cfn.lambda_permission_any_principal
import rego.v1

deny contains res if {
	input.type == "AWS::Lambda::Permission"
	vals := [v |
		c1 := input.attributes["Principal"]
		v := c1
		v != null
	]
	some v in vals
	v in {"*"}
	res := {"msg": sprintf("%s: %s", [input.address, "Lambda permission allows any principal"])}
}
