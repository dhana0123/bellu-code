# METADATA
# title: "Pod shares one process namespace across containers"
# custom:
#   id: iac.k8s.pod-uses-shareprocessnamespace
#   severity: medium
#   description: "Pod shares one process namespace across containers. The pod can see or reach host or neighbor processes."
#   resolution: "Remove shareProcessNamespace."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.pod_uses_shareprocessnamespace
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	spec.shareProcessNamespace == true
	res := {"msg": "Pod shares one process namespace across containers", "path": ["pod_specs", i, "spec"]}
}
