# METADATA
# title: "Container adds the DAC_READ_SEARCH capability"
# custom:
#   id: iac.k8s.container-adds-dac-read-search
#   severity: high
#   description: "Container adds the DAC_READ_SEARCH capability. The capability widens what a process in the container can do on the host."
#   resolution: "Remove DAC_READ_SEARCH from securityContext.capabilities.add."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_adds_dac_read_search
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	some a in object.get(object.get(sc, "capabilities", {}), "add", [])
	upper(a) == "DAC_READ_SEARCH"
	res := {
		"msg": sprintf("container %s: Container adds the DAC_READ_SEARCH capability", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
