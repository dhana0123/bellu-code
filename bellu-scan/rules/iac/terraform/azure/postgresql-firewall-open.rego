# METADATA
# title: "PostgreSQL firewall rule allows all addresses"
# custom:
#   id: iac.azure.postgresql-firewall-open
#   severity: high
#   description: "PostgreSQL firewall rule allows all addresses. The server is reachable from the whole internet."
#   resolution: "Restrict the start and end addresses to known ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.azure.postgresql_firewall_open
import rego.v1

deny contains res if {
	input.type == "azurerm_postgresql_firewall_rule"
	input.attributes["start_ip_address"] in {"0.0.0.0"}
	vals := [v |
		c1 := input.attributes["end_ip_address"]
		v := c1
		v != null
	]
	some v in vals
	v in {"255.255.255.255"}
	res := {"msg": sprintf("%s: %s", [input.address, "PostgreSQL firewall rule allows all addresses"])}
}
