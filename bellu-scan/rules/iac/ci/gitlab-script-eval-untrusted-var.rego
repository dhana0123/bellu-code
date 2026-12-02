# METADATA
# title: "GitLab script passes a user-controlled variable to a shell"
# custom:
#   id: iac.ci.gitlab-script-eval-untrusted-var
#   severity: high
#   description: "A script runs `eval` or `sh -c` with a predefined variable that a user controls, such as the commit message or the branch name. The value is run as shell code, so a crafted commit or branch name can run commands in the job."
#   resolution: "Do not evaluate the value. Quote it as a plain argument, and check it against an allow list first if the script must branch on it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [gitlab-ci]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.gitlab_script_eval_untrusted_var
import rego.v1
runner := `(^|[\s;&|(])eval\b|\b(sh|bash|zsh|dash)\s+-c\b`

untrusted := `\$\{?CI_(COMMIT_(MESSAGE|TITLE|DESCRIPTION|REF_NAME|BRANCH|TAG_MESSAGE)|MERGE_REQUEST_(TITLE|DESCRIPTION|SOURCE_BRANCH_NAME)|EXTERNAL_PULL_REQUEST_SOURCE_BRANCH_NAME)\b`

deny contains res if {
	some s in input.ci_scripts
	regex.match(runner, s.text)
	regex.match(untrusted, s.text)
	res := {
		"msg": "the script runs a user-controlled variable as shell code",
		"path": s.at,
	}
}
