# METADATA
# title: "Linux VM allows password authentication"
# custom:
#   id: iac.azure.vm-linux-password-auth
#   severity: high
#   description: "Linux VM allows password authentication. Passwords can be guessed."
#   resolution: "Set disable_password_authentication = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.vm_linux_password_auth
import rego.v1

deny contains res if {
	input.type == "azurerm_linux_virtual_machine"
	vals := [v |
		c1 := input.attributes["disable_password_authentication"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Linux VM allows password authentication"])}
}
