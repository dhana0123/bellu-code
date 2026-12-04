# METADATA
# title: "ECS container runs in privileged mode"
# custom:
#   id: iac.cfn.ecs-privileged-container
#   severity: critical
#   description: "ECS container runs in privileged mode. A privileged container has host-level access."
#   resolution: "Set Privileged to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.cfn.ecs_privileged_container
import rego.v1

deny contains res if {
	input.type == "AWS::ECS::TaskDefinition"
	vals := [v |
		c1 := input.attributes["ContainerDefinitions"]
		is_array(c1)
		some e2 in c1
		c3 := e2["Privileged"]
		v := c3
		v != null
	]
	some v in vals
	v in {true}
	res := {"msg": sprintf("%s: %s", [input.address, "ECS container runs in privileged mode"])}
}
