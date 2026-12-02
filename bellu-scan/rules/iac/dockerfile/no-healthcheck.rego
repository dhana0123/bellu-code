# METADATA
# title: "Image defines no HEALTHCHECK"
# custom:
#   id: iac.docker.no-healthcheck
#   severity: low
#   description: "Image defines no HEALTHCHECK. The runtime cannot tell a hung service from a healthy one."
#   resolution: "Add a HEALTHCHECK instruction to the final stage."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.docker.no_healthcheck
import rego.v1

has_health(st) if {
	some c in st.commands
	c.cmd == "HEALTHCHECK"
	c.value[0] != "NONE"
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	not has_health(st)
	res := {"msg": "the final stage has no HEALTHCHECK", "path": ["stages", n - 1]}
}
