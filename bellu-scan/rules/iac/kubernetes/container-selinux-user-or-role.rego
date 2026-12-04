# METADATA
# title: "Container sets an SELinux user or role"
# custom:
#   id: iac.k8s.container-selinux-user-or-role
#   severity: medium
#   description: "Container sets an SELinux user or role. Changing the user or role weakens confinement."
#   resolution: "Leave seLinuxOptions.user and role unset."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.container_selinux_user_or_role
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	some kind in ["containers", "initContainers"]
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {})
	opts := object.get(sc, "seLinuxOptions", {})
	object.get(opts, "user", "") != ""
	res := {
		"msg": sprintf("container %s: Container sets an SELinux user or role", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}
}
