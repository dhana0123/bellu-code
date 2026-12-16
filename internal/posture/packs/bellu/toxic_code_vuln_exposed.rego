package bellu.bellu.toxic_code_vuln_exposed

import rego.v1

# Toxic combination: a high or critical code vulnerability finding in a
# repository that either declares a dependency affected by a vulnerability, or
# is deployed as an internet-exposed workload.
#
# Anchored on a `finding` of finding_type "code_vulnerability" and status
# "open". Findings whose verification_state is ai_rejects are still evaluated
# as open findings of their mapped severity: the AI verdict never changes
# status or severity, so it is not consulted here.
#
# Path A: finding -affects-> repository -declares_dependency-> package
#         -affected_by-> vulnerability.
# Path B: finding -affects-> repository -deployed_as-> workload
#         (internet_exposed == "true").

targets(id, rel) := {e.to | some e in bellu.neighbors(id, rel); e.from == id}

severe if input.attributes.severity == "high"

severe if input.attributes.severity == "critical"

anchored if {
	input.attributes.finding_type == "code_vulnerability"
	input.attributes.status == "open"
	severe
}

violation contains {
	"discriminator": vuln,
	"evidence": {"repository": repo, "package": pkg, "vulnerability": vuln},
	"path": [
		{"entity": input.id, "relation": ""},
		{"entity": repo, "relation": "affects"},
		{"entity": pkg, "relation": "declares_dependency"},
		{"entity": vuln, "relation": "affected_by"},
	],
} if {
	anchored
	some repo in targets(input.id, "affects")
	some pkg in targets(repo, "declares_dependency")
	some vuln in targets(pkg, "affected_by")
}

violation contains {
	"discriminator": workload,
	"evidence": {"repository": repo, "workload": workload},
	"path": [
		{"entity": input.id, "relation": ""},
		{"entity": repo, "relation": "affects"},
		{"entity": workload, "relation": "deployed_as"},
	],
} if {
	anchored
	some repo in targets(input.id, "affects")
	some workload in targets(repo, "deployed_as")
	w := bellu.entity(workload)
	w.attributes.internet_exposed == "true"
}
