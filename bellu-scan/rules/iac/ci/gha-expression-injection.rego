# METADATA
# title: "Untrusted expression is interpolated into a shell script"
# custom:
#   id: iac.ci.gha-expression-injection
#   severity: high
#   description: "A `run` step (or a github-script `script`) interpolates a `${{ }}` expression that an outside user controls, such as an issue title or a branch name. The value is pasted into the script before it runs, so it can inject commands."
#   resolution: "Pass the value through an environment variable and read it in the script as a quoted shell variable, for example `env: TITLE: ${{ github.event.pull_request.title }}` and `\"$TITLE\"`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.gha_expression_injection
import rego.v1
untrusted := `\$\{\{[^}]*(github\.head_ref|github\.event\.(issue\.(title|body)|pull_request\.(title|body|head\.ref|head\.label|head\.repo\.default_branch)|comment\.body|review\.body|review_comment\.body|discussion\.(title|body)|pages\.[^}]*page_name|commits\.[^}]*(message|author\.(email|name))|head_commit\.(message|author\.(email|name))|workflow_run\.(head_branch|display_title|head_commit\.(message|author\.(email|name)))|release\.(name|body)))[^}]*\}\}`

deny contains res if {
	some s in input.ci_scripts
	regex.match(untrusted, s.text)
	res := {
		"msg": "the script interpolates an untrusted expression",
		"path": s.at,
	}
}
