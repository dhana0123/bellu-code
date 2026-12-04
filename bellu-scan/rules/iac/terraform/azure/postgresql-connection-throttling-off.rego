# METADATA
# title: "PostgreSQL connection_throttling is off"
# custom:
#   id: iac.azure.postgresql-connection-throttling-off
#   severity: low
#   description: "PostgreSQL connection_throttling is off. Connection and checkpoint activity is not logged."
#   resolution: "Set connection_throttling to on."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.postgresql_connection_throttling_off
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_configuration"
	input.attributes["name"] in {"connection_throttling"}
	vals := [v |
		c1 := input.attributes["value"]
		v := c1
		v != null
	]
	some v in vals
	v in {"off"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL connection_throttling is off"])}
}
