# METADATA
# title: "Pod runs as a Windows HostProcess"
# custom:
#   id: iac.k8s.pod-windows-host-process
#   severity: high
#   description: "Pod runs as a Windows HostProcess. The pod runs directly on the host."
#   resolution: "Do not set hostProcess."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.pod_windows_host_process
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.securityContext.windowsOptions.hostProcess == true
	res := {"msg": "Pod runs as a Windows HostProcess", "path": ["pod_specs", i, "spec"]}
}
