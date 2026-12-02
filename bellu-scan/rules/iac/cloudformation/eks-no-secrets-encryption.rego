# METADATA
# title: "EKS cluster does not encrypt Kubernetes secrets"
# custom:
#   id: iac.cfn.eks-no-secrets-encryption
#   severity: medium
#   description: "EKS cluster does not encrypt Kubernetes secrets. Secrets are stored in etcd without envelope encryption."
#   resolution: "Add EncryptionConfig with a KMS key."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [cloudformation]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.cfn.eks_no_secrets_encryption
import rego.v1

deny contains res if {
	input.type == "AWS::EKS::Cluster"
	vals := [v |
		c1 := input.attributes["EncryptionConfig"]
		v := c1
		v != null
	]
	not input.unknown_keys["EncryptionConfig"]
	count(vals) == 0
	res := {"msg": sprintf("%s: %s", [input.address, "EKS cluster does not encrypt Kubernetes secrets"])}
}
