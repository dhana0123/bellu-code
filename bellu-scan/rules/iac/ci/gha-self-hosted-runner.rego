# METADATA
# title: "Self-hosted runner runs code from untrusted triggers"
# custom:
#   id: iac.ci.gha-self-hosted-runner
#   severity: high
#   description: "A job runs on a self-hosted runner and the workflow can be triggered by pull requests, issue comments or other workflows. Code from outside the team can then run on a machine inside your network, and the runner keeps state between jobs."
#   resolution: "Use GitHub-hosted runners for these triggers, or use ephemeral runners in an isolated network that only run reviewed code."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
package bellu.iac.ci.gha_self_hosted_runner
import rego.v1
risky := {"pull_request", "pull_request_target", "issue_comment", "workflow_run", "issues", "fork"}

triggers contains t if {
	is_string(input["on"])
	t := input["on"]
}

triggers contains t if {
	is_array(input["on"])
	some t in input["on"]
}

triggers contains t if {
	is_object(input["on"])
	some t, _ in input["on"]
}

self_hosted(r) if r == "self-hosted"

self_hosted(r) if {
	is_array(r)
	some x in r
	x == "self-hosted"
}

self_hosted(r) if {
	is_object(r)
	is_array(r.labels)
	some x in r.labels
	x == "self-hosted"
}

deny contains res if {
	some t in triggers
	t in risky
	some id, job in input.jobs
	self_hosted(job["runs-on"])
	res := {
		"msg": sprintf("job %s runs on a self-hosted runner and the workflow runs on %s", [id, t]),
		"path": ["jobs", id, "runs-on"],
	}
}
