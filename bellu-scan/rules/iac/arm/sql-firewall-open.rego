# METADATA
# title: "SQL server firewall allows every address"
# custom:
#   id: iac.arm.sql-firewall-open
#   severity: critical
#   description: "A firewall rule on a SQL server spans 0.0.0.0 to 255.255.255.255. Every host on the internet can reach the database port."
#   resolution: "Allow only the address ranges of your own networks, or use private endpoints."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.arm.sql_firewall_open
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.sql/servers/firewallrules")
	r.properties.startIpAddress == "0.0.0.0"
	r.properties.endIpAddress == "255.255.255.255"
	res := {
		"msg": sprintf("firewall rule %s allows every address", [r.name]),
		"path": array.concat(r.at, ["properties"]),
	}
}
