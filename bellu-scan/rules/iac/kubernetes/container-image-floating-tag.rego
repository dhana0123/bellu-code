# METADATA
# title: "Container image is untagged or uses latest"
# custom:
#   id: iac.k8s.container-image-floating-tag
#   severity: medium
#   description: "Container image is untagged or uses latest. A pull can return different content each time."
#   resolution: "Pin the image to a version tag or digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.k8s.container_image_floating_tag
import rego.v1

floating(img) if not regex.match(`:[^/:]+$`, img)

floating(img) if endswith(img, ":latest")

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	is_string(c.image)
	not contains(c.image, "@")
	floating(c.image)
	res := {
		"msg": sprintf("container %s: Container image is untagged or uses latest", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
