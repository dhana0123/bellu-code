# METADATA
# title: "Image exposes the SSH port"
# custom:
#   id: iac.docker.expose-ssh-port
#   severity: medium
#   description: "Image exposes the SSH port. An SSH daemon in a container adds an extra login path."
#   resolution: "Remove EXPOSE 22 and use the runtime's exec facility."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.expose_ssh_port
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "EXPOSE"
	some p in c.value
	regex.match(`^22(/(tcp|udp))?$`, p)
	res := {"msg": "port 22 is exposed", "path": ["stages", si, "commands", ci]}
}
