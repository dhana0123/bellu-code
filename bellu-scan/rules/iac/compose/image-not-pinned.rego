# METADATA
# title: "Compose image has no tag or uses latest"
# custom:
#   id: iac.compose.image-not-pinned
#   severity: medium
#   description: "A service image has no tag, or the tag is `latest`. The tag moves, so a pull can bring in code that was never reviewed."
#   resolution: "Pin the image to a version tag, or to a digest (`image@sha256:...`)."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.compose.image_not_pinned
import rego.v1

deny contains res if {
	some name, svc in input.services
	img := svc.image
	is_string(img)
	not svc.build
	not contains(img, "@sha256:")
	not contains(img, "$")
	moving(img)
	res := {
		"msg": sprintf("service %s uses the moving image %s", [name, img]),
		"path": ["services", name, "image"],
	}
}

moving(img) if {
	parts := split(img, "/")
	not contains(parts[count(parts) - 1], ":")
}

moving(img) if endswith(img, ":latest")
