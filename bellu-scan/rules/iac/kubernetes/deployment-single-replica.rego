# METADATA
# title: "Deployment runs a single replica"
# custom:
#   id: iac.k8s.deployment-single-replica
#   severity: low
#   description: "Deployment runs a single replica. One failure causes downtime."
#   resolution: "Set replicas to 2 or more."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.deployment_single_replica
import rego.v1

deny contains res if {
	input.kind in {"Deployment"}
	input.spec.replicas == 1
	res := {"msg": "Deployment runs a single replica", "path": ["spec", "replicas"]}
}
