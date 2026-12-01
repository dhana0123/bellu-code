# METADATA
# title: "SQL server allows TLS older than 1.2"
# custom:
#   id: iac.azure.mssql-old-tls
#   severity: medium
#   description: "SQL server allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set minimum_tls_version = 1.2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.azure.mssql_old_tls
import rego.v1

deny contains res if {
	input.type == "azurerm_mssql_server"
	vals := [v |
		c1 := input.attributes["minimum_tls_version"]
		v := c1
		v != null
	]
	not input.unknown_keys["minimum_tls_version"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "SQL server allows TLS older than 1.2"])}
}

deny contains res if {
	input.type == "azurerm_mssql_server"
	vals := [v |
		c1 := input.attributes["minimum_tls_version"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"1.2"}
	res := {"msg": sprintf("%s: %s", [input.address, "SQL server allows TLS older than 1.2"])}
}
