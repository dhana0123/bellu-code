# METADATA
# title: "GitHub Action is not pinned to a full commit SHA"
# custom:
#   id: iac.ci.gha-action-not-pinned
#   severity: high
#   description: "A `uses:` reference to an action or reusable workflow is not pinned to a full 40-character commit SHA. A tag or branch can be moved, so the workflow can run code that was never reviewed."
#   resolution: "Pin the reference to the full commit SHA of a reviewed release, for example `owner/repo@<40 hex>`, and keep the version in a comment."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.gha_action_not_pinned
import rego.v1
deny contains res if {
	some img in input.ci_images
	img.kind in {"action", "workflow"}
	not pinned(img.ref)
	res := {
		"msg": sprintf("%s is not pinned to a full commit SHA", [img.ref]),
		"path": img.at,
	}
}

pinned(ref) if regex.match(`@[0-9a-fA-F]{40}$`, ref)
