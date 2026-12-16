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
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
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
