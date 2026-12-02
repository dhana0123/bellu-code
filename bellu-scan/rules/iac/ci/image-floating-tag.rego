# METADATA
# title: "CI image has no fixed version"
# custom:
#   id: iac.ci.image-floating-tag
#   severity: medium
#   description: "A container image used by the pipeline has no tag, or uses a moving tag such as latest, current or edge, and no digest. A new image can change the build without any change in the repository."
#   resolution: "Pin the image to a version tag and, for release pipelines, to its sha256 digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions, gitlab-ci, azure-pipelines, circleci, bitbucket-pipelines]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.image_floating_tag
import rego.v1
kinds := {"image", "service", "container", "machine", "docker"}

templated(ref) if regex.match(`[$<{%]`, ref)

has_tag(ref) if regex.match(`:[^/:]+$`, ref)

floating(ref) if not has_tag(ref)

floating(ref) if regex.match(`:(latest|current|edge)$`, ref)

deny contains res if {
	some img in input.ci_images
	img.kind in kinds
	not contains(img.ref, "@sha256:")
	not templated(img.ref)
	floating(img.ref)
	res := {
		"msg": sprintf("image %s has no fixed version", [img.ref]),
		"path": img.at,
	}
}
