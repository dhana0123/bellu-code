# METADATA
# title: "API Gateway domain allows TLS 1.0"
# custom:
#   id: iac.aws.apigw-domain-old-tls
#   severity: medium
#   description: "API Gateway domain allows TLS 1.0. Old protocol versions have known weaknesses."
#   resolution: "Set security_policy = TLS_1_2."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:4.2", "SOC2:CC6.7"]
package bellu.iac.aws.apigw_domain_old_tls
import rego.v1

deny contains res if {
	input.type == "aws_api_gateway_domain_name"
	vals := [v |
		c1 := input.attributes["security_policy"]
		v := c1
		v != null
	]
	not input.unknown_keys["security_policy"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway domain allows TLS 1.0"])}
}

deny contains res if {
	input.type == "aws_api_gateway_domain_name"
	vals := [v |
		c1 := input.attributes["security_policy"]
		v := c1
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"TLS_1_2"}
	res := {"msg": sprintf("%s: %s", [input.address, "API Gateway domain allows TLS 1.0"])}
}
