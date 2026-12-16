# METADATA
# title: "Knative container image has no tag or uses latest"
# custom:
#   id: iac.knative.image-not-pinned
#   severity: medium
#   description: "A container image has no tag, or the tag is `latest`. The tag moves, so a new revision can run code that was never reviewed."
#   resolution: "Pin the image to a version tag, or to a digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.knative.image_not_pinned
import rego.v1

deny contains res if {
	some c in input.knative_containers
	img := c.container.image
	is_string(img)
	not contains(img, "@sha256:")
	not contains(img, "$")
	moving(img)
	res := {
		"msg": sprintf("image %s is not pinned", [img]),
		"path": array.concat(c.at, ["image"]),
	}
}

moving(img) if {
	parts := split(img, "/")
	not contains(parts[count(parts) - 1], ":")
}

moving(img) if endswith(img, ":latest")
