# METADATA
# title: "Crossplane package has no version or uses latest"
# custom:
#   id: iac.crossplane.package-not-pinned
#   severity: medium
#   description: "A Provider, Configuration or Function package has no tag, or the tag is `latest`. The package runs in the cluster with cloud credentials, so a changed image runs new code with them."
#   resolution: "Pin the package to a version tag, or to a digest."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [crossplane]
#   compliance: ["NIST-800-53:CM-2", "NIST-800-53:SI-2", "PCI-DSS:6.3", "SOC2:CC7.1"]
package bellu.iac.crossplane.package_not_pinned
import rego.v1

deny contains res if {
	startswith(input.apiVersion, "pkg.crossplane.io/")
	input.kind in {"Provider", "Configuration", "Function"}
	pkg := input.spec.package
	is_string(pkg)
	not contains(pkg, "@sha256:")
	moving(pkg)
	res := {
		"msg": sprintf("package %s is not pinned", [pkg]),
		"path": ["spec", "package"],
	}
}

moving(p) if {
	parts := split(p, "/")
	not contains(parts[count(parts) - 1], ":")
}

moving(p) if endswith(p, ":latest")
