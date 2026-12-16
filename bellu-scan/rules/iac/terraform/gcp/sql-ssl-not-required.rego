# METADATA
# title: "Cloud SQL does not require SSL"
# custom:
#   id: iac.gcp.sql-ssl-not-required
#   severity: high
#   description: "Cloud SQL does not require SSL. Connections can be made without TLS."
#   resolution: "Set ip_configuration.require_ssl = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.gcp.sql_ssl_not_required
import rego.v1

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["settings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["ip_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["require_ssl"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL does not require SSL"])}
}

deny contains res if {
	input.type == "google_sql_database_instance"
	vals := [v |
		c1 := input.attributes["settings"]
		is_array(c1)
		some e2 in c1
		c3 := e2["ip_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["require_ssl"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL does not require SSL"])}
}
