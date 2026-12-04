# METADATA
# title: "Pod sets unsafe sysctls"
# custom:
#   id: iac.k8s.pod-unsafe-sysctls
#   severity: medium
#   description: "Pod sets unsafe sysctls. Unsafe sysctls can affect the node or other pods."
#   resolution: "Use only the safe sysctls."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "NIST-800-53:SC-13", "NIST-800-53:SC-8", "PCI-DSS:2.2", "PCI-DSS:4.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3", "SOC2:CC6.7"]
package bellu.iac.k8s.pod_unsafe_sysctls
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	some s in object.get(object.get(spec, "securityContext", {}), "sysctls", [])
	not s.name in {"kernel.shm_rmid_forced", "net.ipv4.ip_local_port_range", "net.ipv4.ip_unprivileged_port_start", "net.ipv4.tcp_syncookies", "net.ipv4.ping_group_range"}
	res := {"msg": "Pod sets unsafe sysctls", "path": ["pod_specs", i, "spec"]}
}
