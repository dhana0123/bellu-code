# METADATA
# title: "Protobuf enum has a privileged value as its zero value"
# custom:
#   id: iac.grpc.enum-privileged-default
#   severity: high
#   description: "An enum for a role, permission or access level has a privileged value (ADMIN, ROOT, OWNER, ALLOW, ALL) as value 0. In proto3 a missing field reads as 0, so a request without the field gets the privilege."
#   resolution: "Make value 0 an `UNSPECIFIED` or least-privilege value and check it on the server."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [grpc]
#   compliance: ["NIST-800-53:AC-6", "NIST-800-53:CM-7", "PCI-DSS:2.2", "PCI-DSS:7.2", "SOC2:CC6.1", "SOC2:CC6.3"]
package bellu.iac.grpc.enum_privileged_default
import rego.v1

deny contains res if {
	some i, e in input.enums
	regex.match(`(?i)(role|permission|privilege|access|level|scope|grant)`, e.name)
	some j, v in e.values
	v.number == "0"
	regex.match(`(?i)^([a-z0-9]+_)*(admin|root|superuser|owner|all|full|allow|granted|privileged|sudo)$`, v.name)
	res := {
		"msg": sprintf("enum %s has the privileged zero value %s", [e.name, v.name]),
		"path": ["enums", i, "values", j],
	}
}
