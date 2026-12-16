# METADATA
# title: "Binding grants access to anonymous users"
# custom:
#   id: iac.k8s.rbac-binds-anonymous
#   severity: critical
#   description: "Binding grants access to anonymous users. Anyone without credentials gets the role."
#   resolution: "Remove the anonymous subject."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_binds_anonymous
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	some s in input.subjects
	s.name in {"system:anonymous", "system:unauthenticated"}
	res := {"msg": "Binding grants access to anonymous users", "path": ["subjects"]}
}
