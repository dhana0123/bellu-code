# METADATA
# title: "GitLab include is not pinned"
# custom:
#   id: iac.ci.gitlab-include-unpinned
#   severity: medium
#   description: "An `include:` takes a file from another project without a fixed ref, from a branch, from an http URL or from a raw branch URL. The included jobs can change without any change in this repository."
#   resolution: "Pin `ref:` to a full commit SHA or a protected tag, and avoid remote URLs, or pin them to a commit."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [gitlab-ci]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.gitlab_include_unpinned
import rego.v1
branches := {"main", "master", "HEAD", "develop", "dev", "trunk", "latest", "stable"}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "project"
	not is_string(inc.ref)
	res := {
		"msg": sprintf("include of %s has no ref", [inc.target]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind in {"project", "component"}
	is_string(inc.ref)
	inc.ref in branches
	res := {
		"msg": sprintf("include of %s follows the branch %s", [inc.target, inc.ref]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "component"
	is_string(inc.ref)
	regex.match(`^~`, inc.ref)
	res := {
		"msg": sprintf("include of %s follows a moving version", [inc.target]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "remote"
	regex.match(`^http://|/(main|master|HEAD|develop)/`, inc.target)
	res := {
		"msg": sprintf("remote include %s is not pinned", [inc.target]),
		"path": inc.at,
	}
}
