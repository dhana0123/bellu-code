# METADATA
# title: "Cloud SQL has a public IPv4 address"
# custom:
#   id: iac.gcp.sql-public-ipv4
#   severity: medium
#   description: "Cloud SQL has a public IPv4 address. The instance is reachable from the internet."
#   resolution: "Set ip_configuration.ipv4_enabled = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.gcp.sql_public_ipv4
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
		c5 := e4["ipv4_enabled"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL has a public IPv4 address"])}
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
		c5 := e4["ipv4_enabled"]
		v := c5
		v != null
	]
	not input.unknown_keys["settings"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL has a public IPv4 address"])}
}
