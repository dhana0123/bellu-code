# METADATA
# title: "Ansible task installs packages without checking signatures"
# custom:
#   id: iac.ansible.package-signature-check-disabled
#   severity: high
#   description: "A package task sets `disable_gpg_check` or `allow_unauthenticated`. A tampered package is then installed without a warning."
#   resolution: "Remove the setting and import the repository key (`apt_key`, `rpm_key`)."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [ansible]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.ansible.package_signature_check_disabled
import rego.v1

truthy(v) if v == true

truthy(v) if {
	is_string(v)
	lower(v) in {"yes", "true", "on", "1"}
}

deny contains res if {
	some t in input.ansible_tasks
	some key in ["disable_gpg_check", "allow_unauthenticated"]
	t.module in {"apt", "yum", "dnf", "zypper"}
	truthy(t.args[key])
	res := {
		"msg": sprintf("task %s installs without a signature check", [t.name]),
		"path": array.concat(t.at, [t.key, key]),
	}
}
