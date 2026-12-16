# METADATA
# title: "Athena workgroup settings can be overridden"
# custom:
#   id: iac.aws.athena-workgroup-config-not-enforced
#   severity: low
#   description: "Athena workgroup settings can be overridden. Clients can bypass the result location and encryption."
#   resolution: "Set enforce_workgroup_configuration = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.athena_workgroup_config_not_enforced
import rego.v1

deny contains res if {
	input.type == "aws_athena_workgroup"
	vals := [v |
		c1 := input.attributes["configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enforce_workgroup_configuration"]
		v := c3
		v != null
	]
	not input.unknown_keys["configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Athena workgroup settings can be overridden"])}
}

deny contains res if {
	input.type == "aws_athena_workgroup"
	vals := [v |
		c1 := input.attributes["configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["enforce_workgroup_configuration"]
		v := c3
		v != null
	]
	not input.unknown_keys["configuration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "Athena workgroup settings can be overridden"])}
}
