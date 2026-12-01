# METADATA
# title: "Service account mounts its token by default"
# custom:
#   id: iac.k8s.service-account-automounts-token
#   severity: medium
#   description: "Service account mounts its token by default. Every pod using the account gets an API credential."
#   resolution: "Set automountServiceAccountToken to false."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.service_account_automounts_token
import rego.v1

deny contains res if {
	input.kind in {"ServiceAccount"}
	object.get(input, "automountServiceAccountToken", true) != false
	res := {"msg": "Service account mounts its token by default", "path": []}
}
