# METADATA
# title: "Container allows privilege escalation"
# custom:
#   id: iac.k8s.container-allows-privilege-escalation
#   severity: medium
#   description: "Container allows privilege escalation. A process can gain more privileges than its parent."
#   resolution: "Set securityContext.allowPrivilegeEscalation to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.2.5", "NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_allows_privilege_escalation
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(sc, "allowPrivilegeEscalation", true) != false
	res := {
		"msg": sprintf("container %s: Container allows privilege escalation", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
