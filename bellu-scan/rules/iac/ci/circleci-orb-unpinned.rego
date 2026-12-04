# METADATA
# title: "CircleCI orb is not pinned to an exact version"
# custom:
#   id: iac.ci.circleci-orb-unpinned
#   severity: medium
#   description: "An orb is imported with `volatile`, a major or minor version only, or no version. Its commands can change without any change in this config."
#   resolution: "Pin the orb to an exact version, for example `circleci/node@5.1.0`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [circleci]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ci.circleci_orb_unpinned
import rego.v1
deny contains res if {
	some o in input.ci_images
	o.kind == "orb"
	not regex.match(`@\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`, o.ref)
	res := {
		"msg": sprintf("orb %s is not pinned to an exact version", [o.ref]),
		"path": o.at,
	}
}
