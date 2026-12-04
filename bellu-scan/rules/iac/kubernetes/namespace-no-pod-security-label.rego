# METADATA
# title: "Namespace sets no Pod Security enforcement"
# custom:
#   id: iac.k8s.namespace-no-pod-security-label
#   severity: medium
#   description: "Namespace sets no Pod Security enforcement. Privileged pods can run in the namespace."
#   resolution: "Add the pod-security.kubernetes.io/enforce label."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "SOC2:CC7.1"]
package bellu.iac.k8s.namespace_no_pod_security_label
import rego.v1

deny contains res if {
	input.kind in {"Namespace"}
	not input.metadata.labels["pod-security.kubernetes.io/enforce"]
	res := {"msg": "Namespace sets no Pod Security enforcement", "path": ["metadata"]}
}
