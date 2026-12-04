# METADATA
# title: "ECS EFS volume has no in-transit encryption"
# custom:
#   id: iac.aws.ecs-efs-no-transit-encryption
#   severity: medium
#   description: "ECS EFS volume has no in-transit encryption. NFS traffic can be read on the network."
#   resolution: "Set transit_encryption = ENABLED."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.ecs_efs_no_transit_encryption
import rego.v1

deny contains res if {
	input.type == "aws_ecs_task_definition"
	vals := [v |
		c1 := input.attributes["volume"]
		is_array(c1)
		some e2 in c1
		c3 := e2["efs_volume_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["transit_encryption"]
		v := c5
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"ENABLED"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECS EFS volume has no in-transit encryption"])}
}
