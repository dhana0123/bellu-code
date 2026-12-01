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
package bellu.iac.k8s.rbac_binds_default_service_account
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	some s in input.subjects
	s.kind == "ServiceAccount"
	s.name == "default"
	res := {"msg": "Binding grants access to the default service account", "path": ["subjects"]}
}
