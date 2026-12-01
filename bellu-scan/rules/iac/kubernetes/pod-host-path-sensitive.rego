# METADATA
# title: "Pod mounts a sensitive host path"
# custom:
#   id: iac.k8s.pod-host-path-sensitive
#   severity: high
#   description: "Pod mounts a sensitive host path. The path gives access to node credentials or the container runtime."
#   resolution: "Do not mount system paths."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_host_path_sensitive
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	some v in object.get(spec, "volumes", [])
	regex.match(`^/$|^/(etc|proc|sys|root|boot|var/lib/kubelet|var/run|run)(/|$)`, v.hostPath.path)
	res := {"msg": "Pod mounts a sensitive host path", "path": ["pod_specs", i, "spec"]}
}
