# METADATA
# title: "Linux VM allows password login"
# custom:
#   id: iac.arm.vm-password-auth
#   severity: medium
#   description: "A Linux virtual machine sets `disablePasswordAuthentication` to false. Passwords can be guessed, keys cannot."
#   resolution: "Set `disablePasswordAuthentication` to true and add an SSH public key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.arm.vm_password_auth
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.compute/virtualmachines")
	r.properties.osProfile.linuxConfiguration.disablePasswordAuthentication == false
	res := {
		"msg": sprintf("virtual machine %s allows password login", [r.name]),
		"path": array.concat(r.at, ["properties", "osProfile", "linuxConfiguration", "disablePasswordAuthentication"]),
	}
}
