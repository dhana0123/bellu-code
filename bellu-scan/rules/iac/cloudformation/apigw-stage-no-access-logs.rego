# METADATA
# title: "API Gateway stage has no access logging"
# custom:
#   id: iac.cfn.apigw-stage-no-access-logs
#   severity: low
#   description: "API Gateway stage has no access logging. Requests cannot be audited."
#   resolution: "Add AccessLogSetting with a destination."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.cfn.apigw_stage_no_access_logs
import rego.v1

deny contains res if {
	input.type == "AWS::ApiGateway::Stage"
	vals := [v |
		c1 := input.attributes["AccessLogSetting"]
		v := c1
		v != null
	]
	not input.unknown_keys["AccessLogSetting"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway stage has no access logging"])}
}
