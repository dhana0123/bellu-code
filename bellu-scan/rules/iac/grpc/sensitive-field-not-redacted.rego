# METADATA
# title: "Protobuf message has a secret field that is not redacted"
# custom:
#   id: iac.grpc.sensitive-field-not-redacted
#   severity: medium
#   description: "A `string` or `bytes` field is named like a password, token or key and does not set `debug_redact = true`. Logging and debug output of the message then print the secret."
#   resolution: "Add `[debug_redact = true]` to the field, and keep the secret out of logs."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [grpc]
package bellu.iac.grpc.sensitive_field_not_redacted
import rego.v1

deny contains res if {
	some i, m in input.messages
	some j, f in m.fields
	f.type in {"string", "bytes"}
	regex.match(`(?i)(^|_)(password|passwd|secret|token|api_?key|private_?key|credential)s?($|_)`, f.name)
	not regex.match(`(?i)_(count|type|id|name|ttl|url|length|size|expires?|expiry)$`, f.name)
	not f.options.debug_redact == "true"
	res := {
		"msg": sprintf("field %s.%s is not redacted", [m.name, f.name]),
		"path": ["messages", i, "fields", j],
	}
}
