# METADATA
# title: "Athena workgroup results are not encrypted"
# custom:
#   id: iac.aws.athena-workgroup-unencrypted
#   severity: medium
#   description: "Athena workgroup results are not encrypted. Query results are written unencrypted."
#   resolution: "Add encryption_configuration to result_configuration."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.athena_workgroup_unencrypted
import rego.v1

deny contains res if {
	input.type == "aws_athena_workgroup"
	vals := [v |
		c1 := input.attributes["configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["result_configuration"]
		is_array(c3)
		some e4 in c3
		c5 := e4["encryption_configuration"]
		is_array(c5)
		some e6 in c5
		v := e6
		v != null
	]
	not input.unknown_keys["configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Athena workgroup results are not encrypted"])}
}
