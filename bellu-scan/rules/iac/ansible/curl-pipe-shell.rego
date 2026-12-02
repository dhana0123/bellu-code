# METADATA
# title: "Ansible task pipes a download into a shell"
# custom:
#   id: iac.ansible.curl-pipe-shell
#   severity: high
#   description: "A shell task downloads with curl or wget and pipes the result into a shell. The script runs unreviewed and unverified, with the privileges of the task."
#   resolution: "Download the file with `get_url` and a `checksum`, review it, then run it."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.ansible.curl_pipe_shell
import rego.v1

deny contains res if {
	some t in input.ansible_tasks
	t.module in {"shell", "command", "raw"}
	regex.match(`(curl|wget)[^|;&]*\|\s*(sudo\s+)?(ba|z|da|k)?sh\b`, t.cmd)
	res := {
		"msg": sprintf("task %s pipes a download into a shell", [t.name]),
		"path": t.at,
	}
}
