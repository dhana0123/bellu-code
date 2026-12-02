# METADATA
# title: "Pod shares the host network"
# custom:
#   id: iac.k8s.pod-uses-hostnetwork
#   severity: high
#   description: "Pod shares the host network. The pod can see or reach host or neighbor processes."
#   resolution: "Remove hostNetwork."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["CIS:K8S-5.2.4", "NIST-800-53:AC-4", "NIST-800-53:SC-7", "PCI-DSS:1.3", "PCI-DSS:1.4", "SOC2:CC6.6"]
package bellu.iac.k8s.pod_uses_hostnetwork
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.hostNetwork == true
	res := {"msg": "Pod shares the host network", "path": ["pod_specs", i, "spec"]}
}
