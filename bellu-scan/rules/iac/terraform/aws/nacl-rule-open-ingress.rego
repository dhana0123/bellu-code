# METADATA
# title: "Network ACL rule allows ingress from any address"
# custom:
#   id: iac.aws.nacl-rule-open-ingress
#   severity: high
#   description: "Network ACL rule allows ingress from any address. Open ACL rules expose subnets to the internet."
#   resolution: "Restrict cidr_block."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["CIS:AWS-5.1", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.nacl_rule_open_ingress
import rego.v1

deny contains res if {
	input.type == "aws_network_acl_rule"
	input.attributes["egress"] in {false}
	input.attributes["rule_action"] in {"allow"}
	vals := [v |
		c1 := input.attributes["cidr_block"]
		v := c1
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Network ACL rule allows ingress from any address"])}
}
