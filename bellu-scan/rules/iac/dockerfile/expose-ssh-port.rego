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
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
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
