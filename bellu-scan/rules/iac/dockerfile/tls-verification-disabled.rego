# METADATA
# title: "Download or install skips TLS verification"
# custom:
#   id: iac.docker.tls-verification-disabled
#   severity: high
#   description: "Download or install skips TLS verification. A network attacker can replace the content."
#   resolution: "Remove the option that disables certificate checks."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.tls_verification_disabled
import rego.v1

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "RUN"
	line := concat(" ", c.value)
	regex.match(`curl\s[^|;&]*(-k\b|--insecure)|wget\s[^|;&]*--no-check-certificate|strict-ssl\s+false|--trusted-host|NODE_TLS_REJECT_UNAUTHORIZED=0|GIT_SSL_NO_VERIFY`, line)
	res := {
		"msg": "Download or install skips TLS verification",
		"path": ["stages", si, "commands", ci],
	}
}
