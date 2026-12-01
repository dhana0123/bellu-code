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
package bellu.iac.k8s.pod_windows_host_process
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.securityContext.windowsOptions.hostProcess == true
	res := {"msg": "Pod runs as a Windows HostProcess", "path": ["pod_specs", i, "spec"]}
}
