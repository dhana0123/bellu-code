# METADATA
# title: "Pipeline starts a Docker-in-Docker service"
# custom:
#   id: iac.ci.dind-service
#   severity: medium
#   description: "A pipeline service or container runs Docker-in-Docker. That image needs a privileged container, and a job that can start it can escape to the host runner."
#   resolution: "Build images with a daemonless tool such as Kaniko or Buildah, or use a remote build service, so that no privileged container is needed."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [github-actions, gitlab-ci, azure-pipelines, circleci, bitbucket-pipelines]
package bellu.iac.ci.dind_service
import rego.v1
deny contains res if {
	some img in input.ci_images
	img.kind in {"image", "service", "container"}
	regex.match(`dind`, img.ref)
	res := {
		"msg": sprintf("%s needs a privileged container", [img.ref]),
		"path": img.at,
	}
}
