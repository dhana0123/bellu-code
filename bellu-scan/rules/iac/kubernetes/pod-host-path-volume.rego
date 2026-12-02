# METADATA
# title: "Pod mounts a host path"
# custom:
#   id: iac.k8s.pod-host-path-volume
#   severity: medium
#   description: "Pod mounts a host path. The pod can read or change files on the node."
#   resolution: "Use a PersistentVolumeClaim or emptyDir."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.pod_host_path_volume
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	some v in object.get(spec, "volumes", [])
	v.hostPath
	res := {"msg": "Pod mounts a host path", "path": ["pod_specs", i, "spec"]}
}
