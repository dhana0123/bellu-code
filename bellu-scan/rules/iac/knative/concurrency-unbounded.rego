# METADATA
# title: "Knative revision has unlimited concurrency"
# custom:
#   id: iac.knative.concurrency-unbounded
#   severity: low
#   description: "`containerConcurrency: 0` lets one instance take any number of requests at once. A burst or a slow request pattern can exhaust the memory of the instance."
#   resolution: "Set a concurrency limit that the container can serve, for example 80."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [knative]
package bellu.iac.knative.concurrency_unbounded
import rego.v1

deny contains res if {
	input.kind in {"Service", "Configuration"}
	input.spec.template.spec.containerConcurrency == 0
	res := {
		"msg": "the revision has unlimited concurrency",
		"path": ["spec", "template", "spec", "containerConcurrency"],
	}
}
