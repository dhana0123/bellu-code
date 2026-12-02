# METADATA
# title: "Binding grants cluster-admin"
# custom:
#   id: iac.k8s.rbac-binds-cluster-admin
#   severity: high
#   description: "Binding grants cluster-admin. The subjects get full control of the cluster."
#   resolution: "Bind a narrower role."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.1.1", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.rbac_binds_cluster_admin
import rego.v1

deny contains res if {
	input.kind in {"RoleBinding", "ClusterRoleBinding"}
	input.roleRef.name == "cluster-admin"
	res := {"msg": "Binding grants cluster-admin", "path": ["subjects"]}
}
