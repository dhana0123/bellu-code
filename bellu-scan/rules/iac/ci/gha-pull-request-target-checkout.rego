# METADATA
# title: "pull_request_target workflow checks out the pull request head"
# custom:
#   id: iac.ci.gha-pull-request-target-checkout
#   severity: critical
#   description: "A workflow with the `pull_request_target` trigger checks out code from the pull request head. That workflow runs with write access and secrets, so code from a fork runs with them."
#   resolution: "Check out the base ref only, or move the work to a `pull_request` workflow. If the head is needed, build it in a separate unprivileged workflow."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.gha_pull_request_target_checkout
import rego.v1
head_ref := `github\.event\.pull_request\.head\.|github\.head_ref|refs/pull/|github\.event\.workflow_run\.head_`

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

deny contains res if {
	"pull_request_target" in triggers
	some id, job in input.jobs
	some i, step in object.get(job, "steps", [])
	startswith(step.uses, "actions/checkout")
	some key in ["ref", "repository"]
	ref := step["with"][key]
	is_string(ref)
	regex.match(head_ref, ref)
	res := {
		"msg": sprintf("job %s checks out the pull request head (%s)", [id, ref]),
		"path": ["jobs", id, "steps", i, "with", key],
	}
}

deny contains res if {
	"pull_request_target" in triggers
	some id, job in input.jobs
	some i, step in object.get(job, "steps", [])
	is_string(step.run)
	regex.match(`gh\s+pr\s+checkout`, step.run)
	res := {
		"msg": sprintf("job %s checks out the pull request with gh", [id]),
		"path": ["jobs", id, "steps", i, "run"],
	}
}
