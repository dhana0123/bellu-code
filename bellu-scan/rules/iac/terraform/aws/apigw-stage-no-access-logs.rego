# METADATA
# title: "API Gateway stage has no access logs"
# custom:
#   id: iac.aws.apigw-stage-no-access-logs
#   severity: low
#   description: "API Gateway stage has no access logs. Requests cannot be audited."
#   resolution: "Add access_log_settings."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.apigw_stage_no_access_logs
import rego.v1

deny contains res if {
	input.type == "aws_api_gateway_stage"
	vals := [v |
		c1 := input.attributes["access_log_settings"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["access_log_settings"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has no access logs"])}
}
