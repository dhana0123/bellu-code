# METADATA
# title: "IAM role trust policy allows a wildcard principal"
# custom:
#   id: iac.cfn.iam-role-trust-wildcard-principal
#   severity: high
#   description: "IAM role trust policy allows a wildcard principal. A trust policy with Principal * lets any account assume the role."
#   resolution: "Name the accounts or services that may assume the role."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.cfn.iam_role_trust_wildcard_principal
import rego.v1

deny contains res if {
	input.type == "AWS::IAM::Role"
	not input.unknown_keys["AssumeRolePolicyDocument"]
	some st in input.attributes.AssumeRolePolicyDocument.Statement
	st.Effect == "Allow"
	st.Principal in {"*", {"AWS": "*"}}
	res := {"msg": sprintf("%s: %s", [input.address, "IAM role trust policy allows a wildcard principal"])}
}
