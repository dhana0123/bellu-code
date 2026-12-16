# METADATA
# title: "Crossplane security group rule opens SSH or RDP to the internet"
# custom:
#   id: iac.crossplane.sg-open-admin-port
#   severity: critical
#   description: "An AWS security group ingress rule allows 0.0.0.0/0 or ::/0 on port 22 or 3389, or on all ports. Attackers can try passwords and exploits against the machine."
#   resolution: "Limit the CIDR blocks to your own address ranges."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [crossplane]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.crossplane.sg_open_admin_port
import rego.v1

deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "ec2"
	r.kind == "SecurityGroupRule"
	r.for_provider.type == "ingress"
	world(r.for_provider)
	some port in [22, 3389]
	covers(r.for_provider, port)
	res := {
		"msg": sprintf("rule %s opens port %d to the internet", [r.name, port]),
		"path": r.at,
	}
}

world(p) if "0.0.0.0/0" in object.get(p, "cidrBlocks", [])

world(p) if "::/0" in object.get(p, "ipv6CidrBlocks", [])

covers(p, _) if sprintf("%v", [object.get(p, "protocol", "")]) == "-1"

covers(p, port) if {
	object.get(p, "fromPort", -1) <= port
	port <= object.get(p, "toPort", -1)
}
