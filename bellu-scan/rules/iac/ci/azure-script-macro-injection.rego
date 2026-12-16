# METADATA
# title: "Azure script expands a user-controlled macro"
# custom:
#   id: iac.ci.azure-script-macro-injection
#   severity: high
#   description: "A script step uses a `$(...)` macro for a branch name, a commit message or a requester. Azure Pipelines pastes the value into the script text before the shell starts, so a crafted branch name can inject commands."
#   resolution: "Map the value to an environment variable in `env:` and read it as a quoted shell variable."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [azure-pipelines]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.azure_script_macro_injection
import rego.v1
macro := `\$\((Build\.(SourceBranch|SourceBranchName|SourceVersionMessage|RequestedFor|RequestedForEmail)|System\.PullRequest\.(SourceBranch|SourceBranchName|TargetBranch|TargetBranchName))\)`

deny contains res if {
	some s in input.ci_scripts
	regex.match(macro, s.text)
	res := {
		"msg": "the script expands a user-controlled macro",
		"path": s.at,
	}
}
