# METADATA
# title: "Bitbucket script passes a user-controlled variable to a shell"
# custom:
#   id: iac.ci.bitbucket-script-eval-untrusted-var
#   severity: high
#   description: "A script runs `eval` or `sh -c` with a branch or tag variable that a user controls. The value is run as shell code, so a crafted branch name can run commands in the step."
#   resolution: "Do not evaluate the value. Quote it as a plain argument, and check it against an allow list first if the script must branch on it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [bitbucket-pipelines]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.bitbucket_script_eval_untrusted_var
import rego.v1
runner := `(^|[\s;&|(])eval\b|\b(sh|bash|zsh|dash)\s+-c\b`

untrusted := `\$\{?BITBUCKET_(BRANCH|TAG|PR_DESTINATION_BRANCH|BOOKMARK)\b`

deny contains res if {
	some s in input.ci_scripts
	regex.match(runner, s.text)
	regex.match(untrusted, s.text)
	res := {
		"msg": "the script runs a user-controlled variable as shell code",
		"path": s.at,
	}
}
