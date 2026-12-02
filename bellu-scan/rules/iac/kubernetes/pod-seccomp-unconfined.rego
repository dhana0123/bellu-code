# METADATA
# title: "Pod disables seccomp"
# custom:
#   id: iac.k8s.pod-seccomp-unconfined
#   severity: high
#   description: "Pod disables seccomp. System calls are not filtered."
#   resolution: "Use RuntimeDefault."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.pod_seccomp_unconfined
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.securityContext.seccompProfile.type == "Unconfined"
	res := {"msg": "Pod disables seccomp", "path": ["pod_specs", i, "spec"]}
}
