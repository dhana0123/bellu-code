# METADATA
# title: "EKS secrets are not encrypted with KMS"
# custom:
#   id: iac.aws.eks-no-secrets-encryption
#   severity: high
#   description: "EKS secrets are not encrypted with KMS. Secrets are stored base64 encoded only."
#   resolution: "Add encryption_config for secrets."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [terraform]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.aws.eks_no_secrets_encryption
import rego.v1

deny contains res if {
	input.type == "aws_eks_cluster"
	vals := [v |
		c1 := input.attributes["encryption_config"]
		is_array(c1)
		some e2 in c1
		v := e2
		v != null
	]
	not input.unknown_keys["encryption_config"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EKS secrets are not encrypted with KMS"])}
}
