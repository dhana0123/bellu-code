# METADATA
# title: "Container does not drop all capabilities"
# custom:
#   id: iac.k8s.container-keeps-default-capabilities
#   severity: medium
#   description: "Container does not drop all capabilities. The default capability set is larger than most workloads need."
#   resolution: "Set securityContext.capabilities.drop to [ALL]."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.2.9", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_keeps_default_capabilities
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	dropped := {upper(x) | some x in object.get(object.get(sc, "capabilities", {}), "drop", [])}
	not "ALL" in dropped
	res := {
		"msg": sprintf("container %s: Container does not drop all capabilities", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
