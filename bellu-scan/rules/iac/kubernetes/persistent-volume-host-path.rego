# METADATA
# title: "Persistent volume uses a host path"
# custom:
#   id: iac.k8s.persistent-volume-host-path
#   severity: high
#   description: "Persistent volume uses a host path. The volume exposes node files."
#   resolution: "Use a network or CSI volume."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.persistent_volume_host_path
import rego.v1

deny contains res if {
	input.kind in {"PersistentVolume"}
	input.spec.hostPath
	res := {"msg": "Persistent volume uses a host path", "path": ["spec", "hostPath"]}
}
