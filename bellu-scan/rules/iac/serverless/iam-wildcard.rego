# METADATA
# title: "Serverless IAM statement allows every action on every resource"
# custom:
#   id: iac.sls.iam-wildcard
#   severity: high
#   description: "An IAM role statement allows `*` actions on `*` resources. A flaw in any function then gives full control of the account."
#   resolution: "List only the actions and resource ARNs that the function needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.sls.iam_wildcard
import rego.v1

statements contains {"path": ["provider", "iam", "role", "statements", i], "st": st} if {
	some i, st in input.provider.iam.role.statements
}

statements contains {"path": ["provider", "iamRoleStatements", i], "st": st} if {
	some i, st in input.provider.iamRoleStatements
}

statements contains {"path": ["functions", name, "iamRoleStatements", i], "st": st} if {
	some name, fn in input.functions
	some i, st in fn.iamRoleStatements
}

wild(v) if v == "*"

wild(v) if {
	is_array(v)
	"*" in v
}

deny contains res if {
	some s in statements
	object.get(s.st, "Effect", "Allow") == "Allow"
	wild(s.st.Action)
	wild(s.st.Resource)
	res := {
		"msg": "an IAM statement allows every action on every resource",
		"path": s.path,
	}
}
