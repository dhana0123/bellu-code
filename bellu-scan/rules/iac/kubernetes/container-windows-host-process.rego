# METADATA
# title: "Container is a Windows HostProcess"
# custom:
#   id: iac.k8s.container-windows-host-process
#   severity: high
#   description: "Container is a Windows HostProcess. A HostProcess container runs directly on the host."
#   resolution: "Do not set windowsOptions.hostProcess."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_windows_host_process
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	sc.windowsOptions.hostProcess == true
	res := {
		"msg": sprintf("container %s: Container is a Windows HostProcess", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
