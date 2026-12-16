# METADATA
# title: "Bitbucket pipe is not pinned to an exact version"
# custom:
#   id: iac.ci.bitbucket-pipe-unpinned
#   severity: medium
#   description: "A pipe has no version, or a moving one such as latest. Pipes are Docker images that run with the step secrets, so a changed pipe runs new code in your build."
#   resolution: "Pin the pipe to an exact version such as `atlassian/aws-s3-deploy:1.2.0`, or to a digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [bitbucket-pipelines]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.bitbucket_pipe_unpinned
import rego.v1
deny contains res if {
	some p in input.ci_images
	p.kind == "pipe"
	not contains(p.ref, "@sha256:")
	not regex.match(`:\d+\.\d+\.\d+$`, p.ref)
	res := {
		"msg": sprintf("pipe %s is not pinned to an exact version", [p.ref]),
		"path": p.at,
	}
}
