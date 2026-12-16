# METADATA
# title: "EKS public endpoint is open to all addresses"
# custom:
#   id: iac.aws.eks-public-access-open-cidr
#   severity: high
#   description: "EKS public endpoint is open to all addresses. Anyone can reach the API server."
#   resolution: "Restrict public_access_cidrs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-4", "NIST-800-53:AC-6", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.6"]
package bellu.iac.aws.eks_public_access_open_cidr
import rego.v1

deny contains res if {
	input.type == "aws_eks_cluster"
	vals := [v |
		c1 := input.attributes["vpc_config"]
		is_array(c1)
		some e2 in c1
		c3 := e2["public_access_cidrs"]
		is_array(c3)
		some e4 in c3
		v := e4
		v != null
	]
	some v in vals
	v in {"0.0.0.0/0"}
	res := {"msg": sprintf("%s: %s", [input.address, "EKS public endpoint is open to all addresses"])}
}
