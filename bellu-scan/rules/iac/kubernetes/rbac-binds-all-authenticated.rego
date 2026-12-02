# METADATA
# title: "Binding grants access to all authenticated users"
# custom:
#   id: iac.k8s.rbac-binds-all-authenticated
#   severity: high
#   description: "Binding grants access to all authenticated users. Every account in the cluster gets the role."
#   resolution: "Name specific subjects."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-3", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "NIST-800-53:IA-2", "NIST-800-53:IA-5", "PCI-DSS:2.2", "PCI-DSS:7.2", "PCI-DSS:8.3", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_binds_all_authenticated
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	some s in input.subjects
	s.name == "system:authenticated"
	res := {"msg": "Binding grants access to all authenticated users", "path": ["subjects"]}
}
