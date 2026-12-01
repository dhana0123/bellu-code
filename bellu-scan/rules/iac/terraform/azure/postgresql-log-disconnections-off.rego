# METADATA
# title: "PostgreSQL log_disconnections is off"
# custom:
#   id: iac.azure.postgresql-log-disconnections-off
#   severity: low
#   description: "PostgreSQL log_disconnections is off. Connection and checkpoint activity is not logged."
#   resolution: "Set log_disconnections to on."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.postgresql_log_disconnections_off
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_configuration"
	input.attributes["name"] in {"log_disconnections"}
	vals := [v |
		c1 := input.attributes["value"]
		v := c1
		v != null
	]
	some v in vals
	v in {"off"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL log_disconnections is off"])}
}
