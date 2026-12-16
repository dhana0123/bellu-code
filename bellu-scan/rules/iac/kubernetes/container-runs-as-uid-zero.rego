# METADATA
# title: "Container runs as UID 0"
# custom:
#   id: iac.k8s.container-runs-as-uid-zero
#   severity: high
#   description: "Container runs as UID 0. A container breakout gives root on the host."
#   resolution: "Set securityContext.runAsUser to a non-zero UID."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.2.6", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_runs_as_uid_zero
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	sc.runAsUser == 0
	res := {
		"msg": sprintf("container %s: Container runs as UID 0", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
