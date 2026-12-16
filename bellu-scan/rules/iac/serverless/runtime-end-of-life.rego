# METADATA
# title: "Serverless function uses a runtime that Lambda no longer supports"
# custom:
#   id: iac.sls.runtime-end-of-life
#   severity: medium
#   description: "A function or the provider sets a Lambda runtime that has reached the end of support (such as `nodejs18.x`, `python3.8` or `go1.x`). It gets no security patches, and Lambda blocks new deployments of it."
#   resolution: "Move to a supported runtime and test the function."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [serverless]
package bellu.iac.sls.runtime_end_of_life
import rego.v1

old := `^(nodejs(\d|1[0-8])(\.\w+)?|python(2\.7|3\.[0-8])|ruby2\.\d|dotnetcore.*|dotnet[56](\.0)?|go1\.x|java8|provided)$`

runtimes contains {"rt": rt, "path": ["provider", "runtime"]} if {
	rt := input.provider.runtime
	is_string(rt)
}

runtimes contains {"rt": rt, "path": ["functions", name, "runtime"]} if {
	some name, fn in input.functions
	rt := fn.runtime
	is_string(rt)
}

deny contains res if {
	some r in runtimes
	regex.match(old, r.rt)
	res := {
		"msg": sprintf("runtime %s is no longer supported", [r.rt]),
		"path": r.path,
	}
}
