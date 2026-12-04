# METADATA
# title: "Security group egress rule allows any address"
# custom:
#   id: iac.cfn.sg-egress-rule-open
#   severity: medium
#   description: "Security group egress rule allows any address. Unrestricted egress makes data exfiltration easier."
#   resolution: "Restrict CidrIp to the needed destinations."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.sg_egress_rule_open
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::SecurityGroupEgress"
	vals := [v |
		c1 := input.attributes["CidrIp"]
		v := c1
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group egress rule allows any address"])}
}
