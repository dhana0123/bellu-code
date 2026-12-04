# METADATA
# title: "ECR repository does not use KMS encryption"
# custom:
#   id: iac.aws.ecr-no-kms
#   severity: low
#   description: "ECR repository does not use KMS encryption. Images use a service key."
#   resolution: "Set encryption_configuration.encryption_type = KMS."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.aws.ecr_no_kms
import rego.v1

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["encryption_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encryption_type"]
		v := c3
		v != null
	]
	not input.unknown_keys["encryption_configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not use KMS encryption"])}
}

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["encryption_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["encryption_type"]
		v := c3
		v != null
	]
	some v in vals
	is_string(v)
	not v in {"KMS"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not use KMS encryption"])}
}
