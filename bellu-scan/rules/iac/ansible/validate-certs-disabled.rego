# METADATA
# title: "Ansible task turns off TLS certificate validation"
# custom:
#   id: iac.ansible.validate-certs-disabled
#   severity: high
#   description: "A task sets `validate_certs` to false on a module that downloads over HTTPS. A network attacker can then serve any content."
#   resolution: "Remove `validate_certs: false`; install the CA certificate on the host if the server uses a private CA."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.ansible.validate_certs_disabled
import rego.v1

falsy(v) if v == false

falsy(v) if {
	is_string(v)
	lower(v) in {"no", "false", "off", "0"}
}

modules := {"uri", "get_url", "win_get_url", "win_uri", "yum", "dnf", "maven_artifact"}

deny contains res if {
	some t in input.ansible_tasks
	t.module in modules
	falsy(t.args.validate_certs)
	res := {
		"msg": sprintf("task %s turns off certificate validation", [t.name]),
		"path": array.concat(t.at, [t.key, "validate_certs"]),
	}
}
