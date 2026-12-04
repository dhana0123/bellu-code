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
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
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
