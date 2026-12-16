# METADATA
# title: "Cloud SQL accepts connections from any address"
# custom:
#   id: iac.gcp.sql-authorized-network-open
#   severity: high
#   description: "Cloud SQL accepts connections from any address. Anyone can try to connect."
#   resolution: "Restrict authorized_networks."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.6"]
package bellu.iac.gcp.sql_authorized_network_open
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
		c5 := e4["authorized_networks"]
		is_array(c5)
		some e6 in c5
		c7 := e6["value"]
		v := c7
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Cloud SQL accepts connections from any address"])}
}
