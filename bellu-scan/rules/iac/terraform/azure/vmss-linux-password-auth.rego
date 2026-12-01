# METADATA
# title: "Linux scale set allows password authentication"
# custom:
#   id: iac.azure.vmss-linux-password-auth
#   severity: high
#   description: "Linux scale set allows password authentication. Passwords can be guessed."
#   resolution: "Set disable_password_authentication = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.vmss_linux_password_auth
import rego.v1

deny contains res if {
	input.type == "azurerm_linux_virtual_machine_scale_set"
	vals := [v |
		c1 := input.attributes["disable_password_authentication"]
		v := c1
		v != null
	]
	some v in vals
	v in {false}
	res := {"msg": sprintf("%s: %s", [input.address, "Linux scale set allows password authentication"])}
}
