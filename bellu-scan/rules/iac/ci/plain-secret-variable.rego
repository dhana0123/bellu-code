# METADATA
# title: "Secret is set as a plain variable in the pipeline file"
# custom:
#   id: iac.ci.plain-secret-variable
#   severity: high
#   description: "A variable whose name suggests a password, token or key has a literal value in the pipeline file. Anyone who can read the repository can read the value, and it stays in the history."
#   resolution: "Store the value in the secret store of the CI service and reference it by name. Rotate the value that was committed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions, gitlab-ci, azure-pipelines, circleci, bitbucket-pipelines]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.ci.plain_secret_variable
import rego.v1
secret_name := `(?i)(password|passwd|secret|token|api_?key|private_?key|access_?key)`

reference(v) if regex.match(`^\s*$|^\s*\$|\$\{\{|\$\(|<<|^\s*<`, v)

deny contains res if {
	some v in input.ci_variables
	v.kind in {"string", "number"}
	regex.match(secret_name, v.name)
	not reference(v.value)
	res := {
		"msg": sprintf("variable %s holds a literal value", [v.name]),
		"path": v.at,
	}
}
