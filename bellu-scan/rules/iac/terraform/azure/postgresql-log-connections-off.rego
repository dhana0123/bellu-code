# METADATA
# title: "PostgreSQL log_connections is off"
# custom:
#   id: iac.azure.postgresql-log-connections-off
#   severity: low
#   description: "PostgreSQL log_connections is off. Connection and checkpoint activity is not logged."
#   resolution: "Set log_connections to on."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.postgresql_log_connections_off
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_configuration"
	input.attributes["name"] in {"log_connections"}
	vals := [v |
		c1 := input.attributes["value"]
		v := c1
		v != null
	]
	some v in vals
	v in {"off"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL log_connections is off"])}
}
