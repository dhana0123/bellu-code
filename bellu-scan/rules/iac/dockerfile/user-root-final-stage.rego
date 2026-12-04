# METADATA
# title: "Image runs as root"
# custom:
#   id: iac.docker.user-root-final-stage
#   severity: high
#   description: "Image runs as root. A compromise of the process gives root inside the container."
#   resolution: "Add a USER instruction with an unprivileged user before CMD."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
#   compliance: ["CIS:DOCKER-4.1", "NIST-800-53:AC-6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC7.1"]
package bellu.iac.docker.user_root_final_stage
import rego.v1

last_user(st) := u if {
	users := [x | some c in st.commands; c.cmd == "USER"; x := lower(split(c.value[0], ":")[0])]
	count(users) > 0
	u := users[count(users) - 1]
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	not last_user(st)
	res := {"msg": "the final stage sets no USER", "path": ["stages", n - 1]}
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	last_user(st) in {"root", "0"}
	res := {"msg": "the final stage ends as root", "path": ["stages", n - 1]}
}
