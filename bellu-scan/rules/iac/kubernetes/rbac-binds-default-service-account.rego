# METADATA
# title: "Binding grants access to the default service account"
# custom:
#   id: iac.k8s.rbac-binds-default-service-account
#   severity: medium
#   description: "Binding grants access to the default service account. Every pod without its own account gets the role."
#   resolution: "Use a dedicated service account."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC7.1"]
package bellu.iac.k8s.rbac_binds_default_service_account
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	some s in input.subjects
	s.kind == "ServiceAccount"
	s.name == "default"
	res := {"msg": "Binding grants access to the default service account", "path": ["subjects"]}
}
