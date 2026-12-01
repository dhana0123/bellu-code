# METADATA
# title: "ECS task uses host networking"
# custom:
#   id: iac.aws.ecs-host-network-mode
#   severity: medium
#   description: "ECS task uses host networking. Containers share the host network stack."
#   resolution: "Use awsvpc or bridge mode."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.ecs_host_network_mode
import rego.v1

deny contains res if {
	input.type == "aws_ecs_task_definition"
	vals := [v |
		c1 := input.attributes["network_mode"]
		v := c1
		v != null
	]
	some v in vals
	v in {"host"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECS task uses host networking"])}
}
