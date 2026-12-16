# METADATA
# title: "Build upgrades all packages"
# custom:
#   id: iac.docker.apt-upgrade-in-build
#   severity: low
#   description: "Build upgrades all packages. The result depends on the day of the build."
#   resolution: "Pin the base image and install only what you need."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.docker.apt_upgrade_in_build
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`apt(-get)?\s+(-[-a-z]+\s+)*(dist-)?upgrade\b`, line)
	res := {
		"msg": "Build upgrades all packages",
		"path": ["stages", si, "commands", ci],
	}
}
