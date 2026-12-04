# METADATA
# title: "Container is not required to run as non-root"
# custom:
#   id: iac.k8s.container-may-run-as-root
#   severity: medium
#   description: "Container is not required to run as non-root. The image can start as root."
#   resolution: "Set runAsNonRoot to true on the container or the pod."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.2.6", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_may_run_as_root
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(sc, "runAsNonRoot", null) != true
	object.get(object.get(ps.spec, "securityContext", {}), "runAsNonRoot", null) != true
	res := {
		"msg": sprintf("container %s: Container is not required to run as non-root", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
