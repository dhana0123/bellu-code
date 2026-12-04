# METADATA
# title: "Network security group opens SSH or RDP to the internet"
# custom:
#   id: iac.arm.nsg-open-admin-port
#   severity: critical
#   description: "An inbound allow rule has the internet (`*`, `Internet`, `Any` or `0.0.0.0/0`) as the source and covers port 22 or 3389. Attackers can try passwords and exploits against the machine."
#   resolution: "Limit the source to your own address ranges, or use Azure Bastion."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [arm]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.arm.nsg_open_admin_port
import rego.v1

is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}

sources := {"*", "internet", "any", "0.0.0.0/0"}

open_rule(p) if {
	lower(object.get(p, "access", "")) == "allow"
	lower(object.get(p, "direction", "")) == "inbound"
	any_source(p)
	some port in [22, 3389]
	covers(p, port)
}

any_source(p) if {
	s := object.get(p, "sourceAddressPrefix", "")
	is_string(s)
	lower(s) in sources
}

any_source(p) if {
	some s in object.get(p, "sourceAddressPrefixes", [])
	is_string(s)
	lower(s) in sources
}

covers(p, port) if {
	r := object.get(p, "destinationPortRange", "")
	in_range(r, port)
}

covers(p, port) if {
	some r in object.get(p, "destinationPortRanges", [])
	in_range(r, port)
}

in_range(r, _) if r == "*"

in_range(r, port) if {
	is_string(r)
	r == sprintf("%d", [port])
}

in_range(r, port) if {
	is_string(r)
	parts := split(r, "-")
	count(parts) == 2
	to_number(parts[0]) <= port
	port <= to_number(parts[1])
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.network/networksecuritygroups")
	some i, rule in object.get(object.get(r, "properties", {}), "securityRules", [])
	open_rule(object.get(rule, "properties", {}))
	res := {
		"msg": sprintf("network security group %s opens an admin port to the internet", [r.name]),
		"path": array.concat(r.at, ["properties", "securityRules", i]),
	}
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.network/networksecuritygroups/securityrules")
	open_rule(object.get(r, "properties", {}))
	res := {
		"msg": sprintf("security rule %s opens an admin port to the internet", [r.name]),
		"path": r.at,
	}
}
