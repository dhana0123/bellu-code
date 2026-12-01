# METADATA
# title: "Workload runs in the default namespace"
# custom:
#   id: iac.k8s.workload-in-default-namespace
#   severity: low
#   description: "Workload runs in the default namespace. The default namespace gets no isolation or quotas."
#   resolution: "Set metadata.namespace."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.workload_in_default_namespace
import rego.v1

deny contains res if {
	input.kind in {"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob"}
	object.get(input.metadata, "namespace", "default") == "default"
	res := {"msg": "Workload runs in the default namespace", "path": ["metadata"]}
}
