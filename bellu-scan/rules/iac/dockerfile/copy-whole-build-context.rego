# METADATA
# title: "COPY or ADD copies the whole build context"
# custom:
#   id: iac.docker.copy-whole-build-context
#   severity: low
#   description: "COPY or ADD copies the whole build context. Secrets, VCS data and build outputs end up in the image."
#   resolution: "Copy only the files the image needs, and use a .dockerignore file."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [dockerfile]
package bellu.iac.docker.copy_whole_build_context
import rego.v1

from_other_stage(c) if {
	some f in c.flags
	startswith(f, "--from")
}

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd in {"COPY", "ADD"}
	not from_other_stage(c)
	count(c.value) == 2
	c.value[0] in {".", "./", "*"}
	res := {"msg": "the whole build context is copied", "path": ["stages", si, "commands", ci]}
}
