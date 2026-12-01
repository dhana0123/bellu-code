# METADATA
# title: "The default VPC is managed in code"
# custom:
#   id: iac.aws.default-vpc-used
#   severity: low
#   description: "The default VPC is managed in code. The default VPC has permissive defaults and is shared by every workload."
#   resolution: "Create dedicated VPCs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
package bellu.iac.aws.default_vpc_used
import rego.v1

deny contains res if {
	input.type == "aws_default_vpc"
	res := {"msg": sprintf("%s: %s", [input.address, "The default VPC is managed in code"])}
}
