# METADATA
# title: "RDS instance is publicly accessible"
# custom:
#   id: iac.cfn.rds-instance-public
#   severity: critical
#   description: "RDS instance is publicly accessible. A public database endpoint is reachable from the internet."
#   resolution: "Set PubliclyAccessible to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.cfn.rds_instance_public
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["PubliclyAccessible"]
		v := c1
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance is publicly accessible"])}
}
