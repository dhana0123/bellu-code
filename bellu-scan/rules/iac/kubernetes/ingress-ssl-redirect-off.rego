# METADATA
# title: "Ingress disables the HTTPS redirect"
# custom:
#   id: iac.k8s.ingress-ssl-redirect-off
#   severity: medium
#   description: "Ingress disables the HTTPS redirect. Clients can stay on plain HTTP."
#   resolution: "Remove the ssl-redirect false annotation."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.ingress_ssl_redirect_off
import rego.v1

deny contains res if {
	input.kind in {"Ingress"}
	input.metadata.annotations["nginx.ingress.kubernetes.io/ssl-redirect"] == "false"
	res := {"msg": "Ingress disables the HTTPS redirect", "path": ["metadata", "annotations"]}
}
