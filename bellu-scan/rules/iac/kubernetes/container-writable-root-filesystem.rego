# METADATA
# title: "Container root filesystem is writable"
# custom:
#   id: iac.k8s.container-writable-root-filesystem
#   severity: medium
#   description: "Container root filesystem is writable. Malware can change binaries inside the container."
#   resolution: "Set securityContext.readOnlyRootFilesystem to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_writable_root_filesystem
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	object.get(sc, "readOnlyRootFilesystem", false) != true
	res := {
		"msg": sprintf("container %s: Container root filesystem is writable", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
