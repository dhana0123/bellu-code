# METADATA
# title: "Neptune cluster exports no logs"
# custom:
#   id: iac.aws.neptune-no-log-exports
#   severity: low
#   description: "Neptune cluster exports no logs. Audit logs are not available."
#   resolution: "Set enable_cloudwatch_logs_exports."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.neptune_no_log_exports
import rego.v1

deny contains res if {
	input.type == "aws_neptune_cluster"
	vals := [v |
		c1 := input.attributes["enable_cloudwatch_logs_exports"]
		v := c1
		v != null
	]
	not input.unknown_keys["enable_cloudwatch_logs_exports"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "Neptune cluster exports no logs"])}
}
