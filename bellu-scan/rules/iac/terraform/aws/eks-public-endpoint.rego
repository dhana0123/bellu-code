# METADATA
# title: "EKS API endpoint is public"
# custom:
#   id: iac.aws.eks-public-endpoint
#   severity: medium
#   description: "EKS API endpoint is public. The API server is reachable from the internet."
#   resolution: "Set endpoint_public_access = false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.aws.eks_public_endpoint
import rego.v1

deny contains res if {
	input.type == "aws_eks_cluster"
	vals := [v |
		c1 := input.attributes["vpc_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["endpoint_public_access"]
		v := c3
		v != null
	]
	not input.unknown_keys["vpc_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EKS API endpoint is public"])}
}

deny contains res if {
	input.type == "aws_eks_cluster"
	vals := [v |
		c1 := input.attributes["vpc_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["endpoint_public_access"]
		v := c3
		v != null
	]
	not input.unknown_keys["vpc_config"]
	some v in vals
	not v in {false, "false", "FALSE", "False"}
	res := {"msg": sprintf("%s: %s", [input.address, "EKS API endpoint is public"])}
}
