# METADATA
# title: "ECR repository does not scan on push"
# custom:
#   id: iac.aws.ecr-no-scan-on-push
#   severity: medium
#   description: "ECR repository does not scan on push. Vulnerable images go unnoticed."
#   resolution: "Set scan_on_push = true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.ecr_no_scan_on_push
import rego.v1

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["image_scanning_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["scan_on_push"]
		v := c3
		v != null
	]
	not input.unknown_keys["image_scanning_configuration"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not scan on push"])}
}

deny contains res if {
	input.type == "aws_ecr_repository"
	vals := [v |
		c1 := input.attributes["image_scanning_configuration"]
		is_array(c1)
		some e2 in c1
		c3 := e2["scan_on_push"]
		v := c3
		v != null
	]
	not input.unknown_keys["image_scanning_configuration"]
	some v in vals
	not v in {true, "true", "TRUE", "True"}
	res := {"msg": sprintf("%s: %s", [input.address, "ECR repository does not scan on push"])}
}
