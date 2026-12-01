# METADATA
# title: "Base image is untagged or uses latest"
# custom:
#   id: iac.docker.base-image-latest-tag
#   severity: medium
#   description: "Base image is untagged or uses latest. The build is not reproducible and can pull in breaking or unreviewed changes."
#   resolution: "Pin the base image to a version tag or digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.base_image_latest_tag
import rego.v1

stage_names := {n | some s in input.stages; n := s.name; is_string(n)}

floating(img) if not regex.match(`:[^/:]+$`, img)

floating(img) if endswith(img, ":latest")

deny contains res if {
	some si, st in input.stages
	img := st.from
	img != "scratch"
	not contains(img, "$")
	not contains(img, "@")
	not img in stage_names
	floating(img)
	res := {"msg": sprintf("base image %s is not pinned", [img]), "path": ["stages", si]}
}
