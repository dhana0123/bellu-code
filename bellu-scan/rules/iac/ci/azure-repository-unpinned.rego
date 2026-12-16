# METADATA
# title: "Azure Pipelines repository resource is not pinned"
# custom:
#   id: iac.ci.azure-repository-unpinned
#   severity: medium
#   description: "A repository resource has no `ref`, or follows a branch. Templates and scripts from that repository can change without any change in this pipeline."
#   resolution: "Set `ref` to a tag, for example `refs/tags/v1.2.3`, and protect the tag in the other repository."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [azure-pipelines]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.azure_repository_unpinned
import rego.v1
deny contains res if {
	some i, repo in input.resources.repositories
	not repo.ref
	res := {
		"msg": sprintf("repository %s has no ref", [object.get(repo, "repository", "")]),
		"path": ["resources", "repositories", i],
	}
}

deny contains res if {
	some i, repo in input.resources.repositories
	is_string(repo.ref)
	regex.match(`^(refs/heads/)?(main|master|develop|dev|trunk)$|^refs/heads/`, repo.ref)
	res := {
		"msg": sprintf("repository %s follows the branch %s", [object.get(repo, "repository", ""), repo.ref]),
		"path": ["resources", "repositories", i, "ref"],
	}
}
