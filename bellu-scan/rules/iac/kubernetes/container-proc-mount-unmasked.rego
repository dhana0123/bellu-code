# METADATA
# title: "Container uses an unmasked /proc"
# custom:
#   id: iac.k8s.container-proc-mount-unmasked
#   severity: high
#   description: "Container uses an unmasked /proc. Paths that the runtime hides become readable."
#   resolution: "Remove securityContext.procMount or set it to Default."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_proc_mount_unmasked
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	sc.procMount == "Unmasked"
	res := {
		"msg": sprintf("container %s: Container uses an unmasked /proc", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
