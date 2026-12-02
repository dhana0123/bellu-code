# METADATA
# title: "RDS instance is not Multi-AZ"
# custom:
#   id: iac.cfn.rds-instance-single-az
#   severity: low
#   description: "RDS instance is not Multi-AZ. A single zone outage takes the database down."
#   resolution: "Set MultiAZ to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:CP-10", "NIST-800-53:CP-9", "SOC2:A1.2"]
package bellu.iac.cfn.rds_instance_single_az
import rego.v1

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["MultiAZ"]
		v := c1
		v != null
	]
	not input.unknown_keys["MultiAZ"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance is not Multi-AZ"])}
}

deny contains res if {
	input.type == "AWS::RDS::DBInstance"
	vals := [v |
		c1 := input.attributes["MultiAZ"]
		v := c1
		v != null
	]
	not input.unknown_keys["MultiAZ"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "RDS instance is not Multi-AZ"])}
}
