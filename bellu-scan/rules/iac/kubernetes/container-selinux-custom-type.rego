# METADATA
# title: "Container sets a custom SELinux type"
# custom:
#   id: iac.k8s.container-selinux-custom-type
#   severity: medium
#   description: "Container sets a custom SELinux type. Custom types can disable container confinement."
#   resolution: "Use container_t or leave the type unset."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_selinux_custom_type
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	t := object.get(object.get(sc, "seLinuxOptions", {}), "type", "")
	not t in {"", "container_t", "container_init_t", "container_kvm_t"}
	res := {
		"msg": sprintf("container %s: Container sets a custom SELinux type", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
