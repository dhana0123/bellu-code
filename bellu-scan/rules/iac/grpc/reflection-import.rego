# METADATA
# title: "Protobuf file imports the gRPC reflection service"
# custom:
#   id: iac.grpc.reflection-import
#   severity: low
#   description: "The file imports the gRPC reflection definitions. A server that enables reflection tells every caller its full API, which helps an attacker map the service."
#   resolution: "Enable reflection only in development builds, and do not expose it on production listeners."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [grpc]
package bellu.iac.grpc.reflection_import
import rego.v1

deny contains res if {
	some i, imp in input.imports
	contains(imp.path, "grpc/reflection/")
	res := {
		"msg": sprintf("imports %s", [imp.path]),
		"path": ["imports", i],
	}
}
