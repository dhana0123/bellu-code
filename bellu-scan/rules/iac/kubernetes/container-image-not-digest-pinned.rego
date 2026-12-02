# METADATA
# title: "Container image is not pinned by digest"
# custom:
#   id: iac.k8s.container-image-not-digest-pinned
#   severity: low
#   description: "Container image is not pinned by digest. A tag can be moved to different content."
#   resolution: "Reference the image by @sha256 digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.k8s.container_image_not_digest_pinned
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	is_string(c.image)
	not contains(c.image, "@sha256:")
	res := {
		"msg": sprintf("container %s: Container image is not pinned by digest", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
