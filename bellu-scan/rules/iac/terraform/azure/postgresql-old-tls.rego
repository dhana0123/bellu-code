# METADATA
# title: "PostgreSQL server allows TLS older than 1.2"
# custom:
#   id: iac.azure.postgresql-old-tls
#   severity: medium
#   description: "PostgreSQL server allows TLS older than 1.2. Old protocol versions have known weaknesses."
#   resolution: "Set ssl_minimal_tls_version_enforced = TLS1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.azure.postgresql_old_tls
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_server"
	vals := [v |
		c1 := input.attributes["ssl_minimal_tls_version_enforced"]
		v := c1
		v != null
	]
	not input.unknown_keys["ssl_minimal_tls_version_enforced"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL server allows TLS older than 1.2"])}
}

deny contains res if {
	input.type == "azurerm_postgresql_server"
	vals := [v |
		c1 := input.attributes["ssl_minimal_tls_version_enforced"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLS1_2"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL server allows TLS older than 1.2"])}
}
