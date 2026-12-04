# METADATA
# title: "VM custom data holds a credential"
# custom:
#   id: iac.azure.vm-custom-data-secret
#   severity: high
#   description: "VM custom data holds a credential. Custom data is readable from inside the VM and from the API."
#   resolution: "Use Key Vault references."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.azure.vm_custom_data_secret
import rego.v1

deny contains res if {
	input.type in {"azurerm_linux_virtual_machine", "azurerm_windows_virtual_machine"}
	vals := [v |
		c1 := input.attributes["custom_data"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`(?i)(password|secret|token)\s*=\s*\S+`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "VM custom data holds a credential"])}
}
