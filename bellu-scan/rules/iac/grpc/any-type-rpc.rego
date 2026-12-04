# METADATA
# title: "gRPC method takes or returns google.protobuf.Any"
# custom:
#   id: iac.grpc.any-type-rpc
#   severity: low
#   description: "A method uses `google.protobuf.Any` as its request or response type. The server must unpack a type chosen by the caller, so input validation cannot rely on the schema."
#   resolution: "Use a concrete message type, or a `oneof` of the types the method accepts."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [grpc]
package bellu.iac.grpc.any_type_rpc
import rego.v1

deny contains res if {
	some i, s in input.services
	some j, r in s.rpcs
	some key in ["request", "response"]
	r[key] in {"google.protobuf.Any", ".google.protobuf.Any"}
	res := {
		"msg": sprintf("method %s.%s uses Any as its %s", [s.name, r.name, key]),
		"path": ["services", i, "rpcs", j],
	}
}
