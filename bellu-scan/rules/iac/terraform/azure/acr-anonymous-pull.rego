# METADATA
# title: "Container registry allows anonymous pull"
# custom:
#   id: iac.azure.acr-anonymous-pull
#   severity: high
#   description: "Container registry allows anonymous pull. Anyone can download images."
#   resolution: "Set anonymous_pull_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.acr_anonymous_pull
import rego.v1

deny contains res if {
	input.type == "azurerm_container_registry"
	vals := [v |
		c1 := input.attributes["anonymous_pull_enabled"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "Container registry allows anonymous pull"])}
}
