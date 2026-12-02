# METADATA
# title: "Compose service publishes a datastore port on all interfaces"
# custom:
#   id: iac.compose.datastore-port-exposed
#   severity: high
#   description: "A service publishes the port of a database, cache, search or Docker API on every interface of the host. Anyone who can reach the host can reach the datastore."
#   resolution: "Bind the port to the loopback address (`127.0.0.1:6379:6379`), or do not publish it and let services reach it over the compose network."
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: misconfiguration
#   inputs: [docker-compose]
package bellu.iac.compose.datastore_port_exposed
import rego.v1

datastore_ports := {"1433", "2375", "2379", "3306", "5432", "5984", "6379", "9042", "9200", "11211", "27017"}

deny contains res if {
	some p in input.compose_ports
	p.target in datastore_ports
	p.host_ip in {"", "0.0.0.0", "::"}
	res := {
		"msg": sprintf("service %s publishes port %s on all interfaces", [p.service, p.target]),
		"path": p.at,
	}
}
