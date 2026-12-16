# METADATA
# title: "Container disables seccomp"
# custom:
#   id: iac.k8s.container-seccomp-unconfined
#   severity: high
#   description: "Container disables seccomp. System calls are not filtered."
#   resolution: "Use seccompProfile type RuntimeDefault or Localhost."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_seccomp_unconfined
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	sc.seccompProfile.type == "Unconfined"
	res := {
		"msg": sprintf("container %s: Container disables seccomp", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
