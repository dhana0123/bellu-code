# METADATA
# title: "Secret holds a long-lived service account token"
# custom:
#   id: iac.k8s.secret-service-account-token
#   severity: medium
#   description: "Secret holds a long-lived service account token. Long-lived tokens never expire."
#   resolution: "Use the TokenRequest API."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.secret_service_account_token
import rego.v1

deny contains res if {
	input.kind in {"Secret"}
	input.type == "kubernetes.io/service-account-token"
	res := {"msg": "Secret holds a long-lived service account token", "path": ["type"]}
}
