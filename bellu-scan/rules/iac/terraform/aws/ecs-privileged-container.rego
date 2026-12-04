# METADATA
# title: "ECS container runs privileged"
# custom:
#   id: iac.aws.ecs-privileged-container
#   severity: high
#   description: "ECS container runs privileged. A privileged container has host-level access."
#   resolution: "Remove privileged from the container definition."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.aws.ecs_privileged_container
import rego.v1

deny contains res if {
	input.type == "aws_ecs_task_definition"
	vals := [v |
		c1 := input.attributes["container_definitions"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	regex.match(`"privileged"\s*:\s*true`, v)
	res := {"msg": sprintf("%s: %s", [input.address, "ECS container runs privileged"])}
}
