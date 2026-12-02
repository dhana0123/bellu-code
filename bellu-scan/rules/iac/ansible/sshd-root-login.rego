# METADATA
# title: "Ansible task enables SSH root login"
# custom:
#   id: iac.ansible.sshd-root-login
#   severity: high
#   description: "A `lineinfile` task sets `PermitRootLogin yes` in the SSH daemon configuration. Attackers can then try the root password or key directly."
#   resolution: "Set `PermitRootLogin no` (or `prohibit-password`) and log in with a named account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.ansible.sshd_root_login
import rego.v1

deny contains res if {
	some t in input.ansible_tasks
	t.module == "lineinfile"
	line := t.args.line
	is_string(line)
	regex.match(`^\s*PermitRootLogin\s+yes\s*$`, line)
	res := {
		"msg": sprintf("task %s enables SSH root login", [t.name]),
		"path": array.concat(t.at, [t.key, "line"]),
	}
}
