# METADATA
# title: "Custom role allows all actions"
# custom:
#   id: iac.azure.role-definition-wildcard-action
#   severity: high
#   description: "Custom role allows all actions. The role grants every permission in its scope."
#   resolution: "List the actions the role needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.role_definition_wildcard_action
import rego.v1

deny contains res if {
	input.type == "azurerm_role_definition"
	vals := [v |
		c1 := input.attributes["permissions"]
		is_array(c1)
		some e2 in c1
		c3 := e2["actions"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	some v in vals
	v in {"*"}
	res := {"msg": sprintf("%s: %s", [input.address, "Custom role allows all actions"])}
}
