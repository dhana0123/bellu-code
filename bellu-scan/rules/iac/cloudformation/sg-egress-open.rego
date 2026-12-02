# METADATA
# title: "Security group allows egress to any address"
# custom:
#   id: iac.cfn.sg-egress-open
#   severity: medium
#   description: "Security group allows egress to any address. Unrestricted egress makes data exfiltration easier."
#   resolution: "Restrict egress CidrIp to the destinations the workload needs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.sg_egress_open
import rego.v1

deny contains res if {
	input.type == "AWS::EC2::SecurityGroup"
	vals := [v |
		c1 := input.attributes["SecurityGroupEgress"]
		is_array(c1)
		some e2 in c1
		c3 := e2["CidrIp"]
		v := c3
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "Security group allows egress to any address"])}
}
