# METADATA
# title: "Pulumi security group opens SSH or RDP to the internet"
# custom:
#   id: iac.pulumi.sg-open-admin-port
#   severity: critical
#   description: "An AWS security group ingress rule allows 0.0.0.0/0 or ::/0 on port 22 or 3389 (or on all ports). Attackers can try passwords and exploits against the machine."
#   resolution: "Limit `cidrBlocks` to your own address ranges, or use Session Manager."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [pulumi]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.pulumi.sg_open_admin_port
import rego.v1

deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "ec2"
	r.kind == "securitygroup"
	some i, rule in object.get(r.properties, "ingress", [])
	world(rule)
	some port in [22, 3389]
	covers(rule, port)
	res := {
		"msg": sprintf("security group %s opens port %d to the internet", [r.name, port]),
		"path": array.concat(r.at, ["properties", "ingress", i]),
	}
}

world(rule) if "0.0.0.0/0" in object.get(rule, "cidrBlocks", [])

world(rule) if "::/0" in object.get(rule, "ipv6CidrBlocks", [])

covers(rule, _) if sprintf("%v", [object.get(rule, "protocol", "")]) == "-1"

covers(rule, port) if {
	object.get(rule, "fromPort", -1) <= port
	port <= object.get(rule, "toPort", -1)
}
