# METADATA
# title: "Ansible task passes a secret without no_log"
# custom:
#   id: iac.ansible.secret-without-no-log
#   severity: medium
#   description: "A task has a password, token or key argument and does not set `no_log: true`. Ansible prints task arguments in its output and logs, so the secret reaches the console and the CI log."
#   resolution: "Add `no_log: true` to the task."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:10.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC7.2"]
package bellu.iac.ansible.secret_without_no_log
import rego.v1

deny contains res if {
	some t in input.ansible_tasks
	not t.task.no_log == true
	some key, val in t.args
	regex.match(`(?i)^([a-z0-9]+_)*(password|passwd|secret|token|api_key|private_key)$`, key)
	is_string(val)
	val != ""
	res := {
		"msg": sprintf("task %s passes %s without no_log", [t.name, key]),
		"path": array.concat(t.at, [t.key, key]),
	}
}
