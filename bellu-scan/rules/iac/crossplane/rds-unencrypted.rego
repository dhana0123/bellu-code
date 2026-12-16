# METADATA
# title: "Crossplane database storage is not encrypted"
# custom:
#   id: iac.crossplane.rds-unencrypted
#   severity: high
#   description: "An AWS RDS managed resource sets `storageEncrypted` to false. The data and the snapshots are stored unencrypted."
#   resolution: "Set `storageEncrypted` to true."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [crossplane]
#   compliance: ["NIST-800-53:SC-12", "NIST-800-53:SC-28", "PCI-DSS:3.5", "SOC2:CC6.1"]
package bellu.iac.crossplane.rds_unencrypted
import rego.v1

deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "rds"
	r.kind in {"Instance", "DBInstance", "Cluster", "DBCluster"}
	r.for_provider.storageEncrypted == false
	res := {
		"msg": sprintf("%s %s is not encrypted", [r.kind, r.name]),
		"path": array.concat(r.at, ["storageEncrypted"]),
	}
}
