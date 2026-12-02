# METADATA
# title: "ECS service assigns public IPs"
# custom:
#   id: iac.aws.ecs-service-public-ip
#   severity: medium
#   description: "ECS service assigns public IPs. Tasks become reachable from the internet."
#   resolution: "Set assign_public_ip = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.ecs_service_public_ip
import rego.v1

deny contains res if {
	input.type == "aws_ecs_service"
	vals := [v |
		c1 := input.attributes["network_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["assign_public_ip"]
		v := c3
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "ECS service assigns public IPs"])}
}
