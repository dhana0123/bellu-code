# METADATA
# title: "Pod mounts the service account token"
# custom:
#   id: iac.k8s.pod-automounts-service-account-token
#   severity: medium
#   description: "Pod mounts the service account token. A compromised pod can call the API server."
#   resolution: "Set automountServiceAccountToken to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.pod_automounts_service_account_token
import rego.v1

deny contains res if {
	some i, ps in input.pod_specs
	spec := ps.spec
	object.get(spec, "automountServiceAccountToken", true) != false
	res := {"msg": "Pod mounts the service account token", "path": ["pod_specs", i, "spec"]}
}
