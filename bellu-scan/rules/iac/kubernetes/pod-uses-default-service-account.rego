# METADATA
# title: "Pod uses the default service account"
# custom:
#   id: iac.k8s.pod-uses-default-service-account
#   severity: low
#   description: "Pod uses the default service account. Permissions granted to the default account reach every pod."
#   resolution: "Create a dedicated service account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.5", "NIST-800-53:AC-6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC7.1"]
package bellu.iac.k8s.pod_uses_default_service_account
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	object.get(spec, "serviceAccountName", "default") == "default"
	res := {"msg": "Pod uses the default service account", "path": ["pod_specs", i, "spec"]}
}
