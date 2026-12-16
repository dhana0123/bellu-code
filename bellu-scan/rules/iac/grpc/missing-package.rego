# METADATA
# title: "Protobuf file has no package"
# custom:
#   id: iac.grpc.missing-package
#   severity: low
#   description: "A file that defines messages or services has no `package`. Its names live in the global namespace and can clash with, or be confused with, the names of other files."
#   resolution: "Add a versioned `package`, for example `package acme.billing.v1;`."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [grpc]
package bellu.iac.grpc.missing_package
import rego.v1

deny contains res if {
	input.package == null
	count(input.messages) + count(input.services) > 0
	res := {
		"msg": "the file has no package",
		"path": [],
	}
}
