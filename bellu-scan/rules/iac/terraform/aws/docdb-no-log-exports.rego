# METADATA
# title: "DocumentDB cluster exports no logs"
# custom:
#   id: iac.aws.docdb-no-log-exports
#   severity: low
#   description: "DocumentDB cluster exports no logs. Audit logs are not available."
#   resolution: "Set enabled_cloudwatch_logs_exports."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.docdb_no_log_exports
import rego.v1

deny contains res if {
	input.type == "aws_docdb_cluster"
	vals := [v |
		c1 := input.attributes["enabled_cloudwatch_logs_exports"]
		v := c1
		v != null
	]
	not input.unknown_keys["enabled_cloudwatch_logs_exports"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "DocumentDB cluster exports no logs"])}
}
