# METADATA
# title: "Container has no seccomp profile"
# custom:
#   id: iac.k8s.container-no-seccomp-profile
#   severity: low
#   description: "Container has no seccomp profile. The runtime default may not apply."
#   resolution: "Set seccompProfile.type to RuntimeDefault on the pod or container."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.7.2", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_no_seccomp_profile
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	not sc.seccompProfile
	not ps.spec.securityContext.seccompProfile
	res := {
		"msg": sprintf("container %s: Container has no seccomp profile", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
