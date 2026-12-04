# METADATA
# title: "ConfigMap holds a secret-like key"
# custom:
#   id: iac.k8s.configmap-secret-like-key
#   severity: medium
#   description: "ConfigMap holds a secret-like key. ConfigMaps are not protected like Secrets."
#   resolution: "Move the value to a Secret."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:8.3", "SOC2:CC6.1"]
package bellu.iac.k8s.configmap_secret_like_key
import rego.v1

deny contains res if {
	input.kind in {"ConfigMap"}
	some key, _ in input.data
	regex.match(`(?i)(password|passwd|secret|token|api_?key|private_?key)`, key)
	res := {"msg": "ConfigMap holds a secret-like key", "path": ["data"]}
}
