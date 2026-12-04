# METADATA
# title: "EKS control plane logging is off"
# custom:
#   id: iac.aws.eks-no-control-plane-logs
#   severity: medium
#   description: "EKS control plane logging is off. API and audit activity is not recorded."
#   resolution: "Set enabled_cluster_log_types."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:AU-12", "NIST-800-53:AU-2", "PCI-DSS:10.2", "SOC2:CC7.2"]
package bellu.iac.aws.eks_no_control_plane_logs
import rego.v1

deny contains res if {
	input.type == "aws_eks_cluster"
	vals := [v |
		c1 := input.attributes["enabled_cluster_log_types"]
		v := c1
		v != null
	]
	not input.unknown_keys["enabled_cluster_log_types"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EKS control plane logging is off"])}
}
