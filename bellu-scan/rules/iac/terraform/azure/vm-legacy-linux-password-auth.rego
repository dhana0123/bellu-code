# METADATA
# title: "Linux VM allows password authentication"
# custom:
#   id: iac.azure.vm-legacy-linux-password-auth
#   severity: high
#   description: "Linux VM allows password authentication. Passwords can be guessed."
#   resolution: "Set disable_password_authentication = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.vm_legacy_linux_password_auth
import rego.v1

deny contains res if {
	input.type == "azurerm_virtual_machine"
	vals := [v |
		c1 := input.attributes["os_profile_linux_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["disable_password_authentication"]
		v := c3
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Linux VM allows password authentication"])}
}
