# METADATA
# title: "Ingress has no TLS"
# custom:
#   id: iac.k8s.ingress-no-tls
#   severity: medium
#   description: "Ingress has no TLS. Traffic is not encrypted."
#   resolution: "Add spec.tls."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [kubernetes]
package bellu.iac.k8s.ingress_no_tls
import rego.v1

deny contains res if {
	input.kind in {"Ingress"}
	count(object.get(input.spec, "tls", [])) == 0
	res := {"msg": "Ingress has no TLS", "path": ["spec"]}
}
