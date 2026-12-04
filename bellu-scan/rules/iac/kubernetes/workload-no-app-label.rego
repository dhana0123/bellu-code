# METADATA
# title: "Workload has no app label"
# custom:
#   id: iac.k8s.workload-no-app-label
#   severity: low
#   description: "Workload has no app label. Services and policies cannot select it reliably."
#   resolution: "Add the app.kubernetes.io/name label."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.workload_no_app_label
import rego.v1

deny contains res if {
	input.kind in {"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob"}
	not input.metadata.labels["app.kubernetes.io/name"]
	not input.metadata.labels.app
	res := {"msg": "Workload has no app label", "path": ["metadata"]}
}
