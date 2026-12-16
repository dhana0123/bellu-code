# METADATA
# title: "Binding grants the system:masters group"
# custom:
#   id: iac.k8s.rbac-binds-system-masters
#   severity: critical
#   description: "Binding grants the system:masters group. The group bypasses all authorization."
#   resolution: "Remove the subject."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.7", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_binds_system_masters
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	some s in input.subjects
	s.name == "system:masters"
	res := {"msg": "Binding grants the system:masters group", "path": ["subjects"]}
}
