# METADATA
# title: "Workload disables AppArmor"
# custom:
#   id: iac.k8s.workload-apparmor-unconfined
#   severity: high
#   description: "Workload disables AppArmor. The container runs without a mandatory access control profile."
#   resolution: "Use runtime/default or a localhost profile."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.k8s.workload_apparmor_unconfined
import rego.v1

unconfined(annotations) if {
	some key, val in annotations
	startswith(key, "container.apparmor.security.beta.kubernetes.io/")
	val == "unconfined"
}

deny contains res if {
	input.kind in {"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"}
	annotations := object.get(input.metadata, "annotations", {})
	unconfined(annotations)
	res := {"msg": "AppArmor is disabled", "path": ["metadata", "annotations"]}
}

deny contains res if {
	input.kind in {"Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"}
	annotations := input.spec.template.metadata.annotations
	unconfined(annotations)
	res := {"msg": "AppArmor is disabled", "path": ["spec", "template", "metadata", "annotations"]}
}
