# METADATA
# title: "Athena workgroup does not encrypt query results"
# custom:
#   id: iac.cfn.athena-results-unencrypted
#   severity: medium
#   description: "Athena workgroup does not encrypt query results. Result files are stored unencrypted."
#   resolution: "Set EncryptionConfiguration under ResultConfiguration."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.cfn.athena_results_unencrypted
import rego.v1

deny contains res if {
	input.type == "AWS::Athena::WorkGroup"
	vals := [v |
		c1 := input.attributes["WorkGroupConfiguration"]
		c2 := c1["ResultConfiguration"]
		c3 := c2["EncryptionConfiguration"]
		v := c3
		v != null
	]
	not input.unknown_keys["WorkGroupConfiguration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Athena workgroup does not encrypt query results"])}
}
