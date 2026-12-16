#!/usr/bin/env python3
"""Writes the Rego rules and fixtures for docker-compose, Ansible, ARM (and
compiled Bicep), Pulumi, Serverless, OpenAPI, gRPC, Crossplane and Knative
(task 21.52, Req 24.10).

Original rule text, written from the vendor documentation of each format.
Nothing here is derived from another rule set. Run from any directory:
python3 crates/bellu-scan-iac/gen/formats.py
"""
import os
import shutil
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import lib  # noqa: E402

DIRS = ["compose", "ansible", "arm", "pulumi", "serverless", "openapi", "grpc", "crossplane", "knative"]
SECRET = r"(?i)(password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)"
SECRET_SKIP = r"(?i)(_file|_path|_url|_name|_id|_type|_count|_ttl)$"


for _d in DIRS:
    shutil.rmtree(os.path.join(lib.RULES, _d), ignore_errors=True)


def rule(d, slug, rid, sev, title, desc, res, inputs, body, fail, passing, ext="yaml"):
    lib.write_rule(f"{d}", slug, rid, title, sev, desc, res, [inputs], body, fail, passing, ext)


# ------------------------------------------------------------ docker-compose
C = "compose"
rule(C, "privileged", "iac.compose.privileged", "high",
     "Compose service runs privileged",
     "A service sets `privileged: true`. The container gets every device and capability of the host and can escape to it.",
     "Remove `privileged` and add only the capabilities the service needs with `cap_add`.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	svc.privileged == true
	res := {
		"msg": sprintf("service %s runs privileged", [name]),
		"path": ["services", name, "privileged"],
	}
}
''',
     "services:\n  web:\n    image: nginx:1.27\n    privileged: true\n",
     "services:\n  web:\n    image: nginx:1.27\n    privileged: false\n")

rule(C, "docker-socket-mount", "iac.compose.docker-socket-mount", "high",
     "Compose service mounts the Docker socket",
     "A service mounts the Docker socket. Anything that can write to the socket controls the host, so a flaw in the service gives root on the host.",
     "Remove the socket mount, or put a restricted socket proxy in front of the Docker API.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	some i, v in object.get(svc, "volumes", [])
	socket_mount(v)
	res := {
		"msg": sprintf("service %s mounts the Docker socket", [name]),
		"path": ["services", name, "volumes", i],
	}
}

socket_mount(v) if {
	is_string(v)
	regex.match(`(^|:)/(var/)?run/docker\\.sock(:|$)`, v)
}

socket_mount(v) if {
	is_object(v)
	src := object.get(v, "source", "")
	is_string(src)
	regex.match(`^/(var/)?run/docker\\.sock$`, src)
}
''',
     "services:\n  agent:\n    image: ci-agent:2.1\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n",
     "services:\n  agent:\n    image: ci-agent:2.1\n    volumes:\n      - ./work:/work\n")

rule(C, "host-network", "iac.compose.host-network", "medium",
     "Compose service uses the host network",
     "A service sets `network_mode: host`. It shares the network stack of the host, so it can reach host-only services and is not isolated by the compose network.",
     "Use a compose network and publish only the ports that are needed.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	svc.network_mode == "host"
	res := {
		"msg": sprintf("service %s uses the host network", [name]),
		"path": ["services", name, "network_mode"],
	}
}
''',
     "services:\n  web:\n    image: nginx:1.27\n    network_mode: host\n",
     "services:\n  web:\n    image: nginx:1.27\n    network_mode: bridge\n")

rule(C, "env-plain-secret", "iac.compose.env-plain-secret", "high",
     "Compose service sets a secret in an environment variable",
     "An environment variable that looks like a password, token or key has a literal value in the compose file. The value is stored in version control and shows in `docker inspect`.",
     "Read the value from a Docker secret or from an environment variable of the host (`${NAME}`), and keep the file outside the repository.",
     "docker-compose", '''
deny contains res if {
	some e in input.compose_env
	is_string(e.value)
	e.value != ""
	not startswith(e.value, "$")
	not lower(e.value) in {"true", "false", "yes", "no", "0", "1"}
	regex.match(`%s`, e.name)
	not regex.match(`%s`, e.name)
	res := {
		"msg": sprintf("service %%s sets %%s to a literal value", [e.service, e.name]),
		"path": e.at,
	}
}
''' % (SECRET, SECRET_SKIP),
     "services:\n  db:\n    image: postgres:16\n    environment:\n      POSTGRES_PASSWORD: s3cretpass\n",
     "services:\n  db:\n    image: postgres:16\n    environment:\n      POSTGRES_PASSWORD_FILE: /run/secrets/db_password\n      OTHER: ${OTHER_VALUE}\n")

rule(C, "cap-add-dangerous", "iac.compose.cap-add-dangerous", "high",
     "Compose service adds a dangerous Linux capability",
     "A service adds ALL, SYS_ADMIN, SYS_MODULE, SYS_PTRACE, NET_ADMIN or DAC_READ_SEARCH. These capabilities let a process in the container change the kernel, the network or other processes.",
     "Drop the capability, or add a narrower one, for example `NET_BIND_SERVICE`.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	some i, c in object.get(svc, "cap_add", [])
	is_string(c)
	regex.match(`^(CAP_)?(ALL|SYS_ADMIN|SYS_MODULE|SYS_PTRACE|NET_ADMIN|DAC_READ_SEARCH)$`, upper(c))
	res := {
		"msg": sprintf("service %s adds the capability %s", [name, c]),
		"path": ["services", name, "cap_add", i],
	}
}
''',
     "services:\n  vpn:\n    image: vpn:1.4\n    cap_add:\n      - NET_ADMIN\n",
     "services:\n  vpn:\n    image: vpn:1.4\n    cap_add:\n      - NET_BIND_SERVICE\n")

rule(C, "image-not-pinned", "iac.compose.image-not-pinned", "medium",
     "Compose image has no tag or uses latest",
     "A service image has no tag, or the tag is `latest`. The tag moves, so a pull can bring in code that was never reviewed.",
     "Pin the image to a version tag, or to a digest (`image@sha256:...`).",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	img := svc.image
	is_string(img)
	not svc.build
	not contains(img, "@sha256:")
	not contains(img, "$")
	moving(img)
	res := {
		"msg": sprintf("service %s uses the moving image %s", [name, img]),
		"path": ["services", name, "image"],
	}
}

moving(img) if {
	parts := split(img, "/")
	not contains(parts[count(parts) - 1], ":")
}

moving(img) if endswith(img, ":latest")
''',
     "services:\n  web:\n    image: nginx:latest\n  cache:\n    image: redis\n",
     "services:\n  web:\n    image: nginx:1.27.1\n  local:\n    build: .\n    image: app\n")

rule(C, "datastore-port-exposed", "iac.compose.datastore-port-exposed", "high",
     "Compose service publishes a datastore port on all interfaces",
     "A service publishes the port of a database, cache, search or Docker API on every interface of the host. Anyone who can reach the host can reach the datastore.",
     "Bind the port to the loopback address (`127.0.0.1:6379:6379`), or do not publish it and let services reach it over the compose network.",
     "docker-compose", '''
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
''',
     "services:\n  cache:\n    image: redis:7.2\n    ports:\n      - \"6379:6379\"\n",
     "services:\n  cache:\n    image: redis:7.2\n    ports:\n      - \"127.0.0.1:6379:6379\"\n")

rule(C, "host-namespace", "iac.compose.host-namespace", "high",
     "Compose service shares a host namespace",
     "A service sets `pid`, `ipc`, `uts` or `userns_mode` to `host`. The container then sees the processes, memory or user IDs of the host.",
     "Remove the setting so the container gets its own namespace.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	some key in ["pid", "ipc", "uts", "userns_mode"]
	svc[key] == "host"
	res := {
		"msg": sprintf("service %s sets %s to host", [name, key]),
		"path": ["services", name, key],
	}
}
''',
     "services:\n  monitor:\n    image: agent:3.0\n    pid: host\n",
     "services:\n  monitor:\n    image: agent:3.0\n")

rule(C, "security-opt-unconfined", "iac.compose.security-opt-unconfined", "high",
     "Compose service turns off seccomp or AppArmor",
     "A `security_opt` entry sets seccomp or AppArmor to `unconfined`. The container loses the default syscall and file access filter.",
     "Remove the entry, or point it at a custom profile that allows only what the service needs.",
     "docker-compose", '''
deny contains res if {
	some name, svc in input.services
	some i, o in object.get(svc, "security_opt", [])
	is_string(o)
	regex.match(`^(seccomp|apparmor)[:=]unconfined$`, lower(o))
	res := {
		"msg": sprintf("service %s sets %s", [name, o]),
		"path": ["services", name, "security_opt", i],
	}
}
''',
     "services:\n  app:\n    image: app:1.0\n    security_opt:\n      - seccomp:unconfined\n",
     "services:\n  app:\n    image: app:1.0\n    security_opt:\n      - no-new-privileges:true\n")

# ------------------------------------------------------------------- Ansible
A = "ansible"
PLAY = "- hosts: all\n  tasks:\n"
FALSY = '''
falsy(v) if v == false

falsy(v) if {
	is_string(v)
	lower(v) in {"no", "false", "off", "0"}
}
'''
TRUTHY = '''
truthy(v) if v == true

truthy(v) if {
	is_string(v)
	lower(v) in {"yes", "true", "on", "1"}
}
'''
rule(A, "validate-certs-disabled", "iac.ansible.validate-certs-disabled", "high",
     "Ansible task turns off TLS certificate validation",
     "A task sets `validate_certs` to false on a module that downloads over HTTPS. A network attacker can then serve any content.",
     "Remove `validate_certs: false`; install the CA certificate on the host if the server uses a private CA.",
     "ansible", FALSY + '''
modules := {"uri", "get_url", "win_get_url", "win_uri", "yum", "dnf", "maven_artifact"}

deny contains res if {
	some t in input.ansible_tasks
	t.module in modules
	falsy(t.args.validate_certs)
	res := {
		"msg": sprintf("task %s turns off certificate validation", [t.name]),
		"path": array.concat(t.at, [t.key, "validate_certs"]),
	}
}
''',
     PLAY + "    - name: fetch the installer\n      ansible.builtin.get_url:\n        url: https://example.org/installer.tgz\n        dest: /tmp/installer.tgz\n        validate_certs: false\n",
     PLAY + "    - name: fetch the installer\n      ansible.builtin.get_url:\n        url: https://example.org/installer.tgz\n        dest: /tmp/installer.tgz\n        checksum: sha256:0123456789abcdef\n")

rule(A, "package-signature-check-disabled", "iac.ansible.package-signature-check-disabled", "high",
     "Ansible task installs packages without checking signatures",
     "A package task sets `disable_gpg_check` or `allow_unauthenticated`. A tampered package is then installed without a warning.",
     "Remove the setting and import the repository key (`apt_key`, `rpm_key`).",
     "ansible", TRUTHY + '''
deny contains res if {
	some t in input.ansible_tasks
	some key in ["disable_gpg_check", "allow_unauthenticated"]
	t.module in {"apt", "yum", "dnf", "zypper"}
	truthy(t.args[key])
	res := {
		"msg": sprintf("task %s installs without a signature check", [t.name]),
		"path": array.concat(t.at, [t.key, key]),
	}
}
''',
     PLAY + "    - name: install the agent\n      ansible.builtin.yum:\n        name: agent\n        disable_gpg_check: true\n",
     PLAY + "    - name: install the agent\n      ansible.builtin.yum:\n        name: agent\n        state: present\n")

rule(A, "curl-pipe-shell", "iac.ansible.curl-pipe-shell", "high",
     "Ansible task pipes a download into a shell",
     "A shell task downloads with curl or wget and pipes the result into a shell. The script runs unreviewed and unverified, with the privileges of the task.",
     "Download the file with `get_url` and a `checksum`, review it, then run it.",
     "ansible", '''
deny contains res if {
	some t in input.ansible_tasks
	t.module in {"shell", "command", "raw"}
	regex.match(`(curl|wget)[^|;&]*\\|\\s*(sudo\\s+)?(ba|z|da|k)?sh\\b`, t.cmd)
	res := {
		"msg": sprintf("task %s pipes a download into a shell", [t.name]),
		"path": t.at,
	}
}
''',
     PLAY + "    - name: install the tool\n      ansible.builtin.shell: curl -fsSL https://example.org/install.sh | sh\n",
     PLAY + "    - name: install the tool\n      ansible.builtin.shell: ./install.sh\n")

rule(A, "secret-without-no-log", "iac.ansible.secret-without-no-log", "medium",
     "Ansible task passes a secret without no_log",
     "A task has a password, token or key argument and does not set `no_log: true`. Ansible prints task arguments in its output and logs, so the secret reaches the console and the CI log.",
     "Add `no_log: true` to the task.",
     "ansible", '''
deny contains res if {
	some t in input.ansible_tasks
	not t.task.no_log == true
	some key, val in t.args
	regex.match(`(?i)^([a-z0-9]+_)*(password|passwd|secret|token|api_key|private_key)$`, key)
	is_string(val)
	val != ""
	res := {
		"msg": sprintf("task %s passes %s without no_log", [t.name, key]),
		"path": array.concat(t.at, [t.key, key]),
	}
}
''',
     PLAY + "    - name: create the service user\n      ansible.builtin.user:\n        name: svc\n        password: \"{{ svc_password_hash }}\"\n",
     PLAY + "    - name: create the service user\n      ansible.builtin.user:\n        name: svc\n        password: \"{{ svc_password_hash }}\"\n      no_log: true\n")

rule(A, "world-writable-mode", "iac.ansible.world-writable-mode", "high",
     "Ansible task makes a file writable by everyone",
     "A task sets a file mode that gives write access to others (for example `0777` or `o+w`). Any local user can then change the file.",
     "Use a mode without the write bit for others, for example `0644` or `0750`.",
     "ansible", '''
deny contains res if {
	some t in input.ansible_tasks
	mode := sprintf("%v", [t.args.mode])
	world_writable(mode)
	res := {
		"msg": sprintf("task %s sets the mode %s", [t.name, mode]),
		"path": array.concat(t.at, [t.key, "mode"]),
	}
}

world_writable(m) if regex.match(`^[0-7]?[0-7]{2}[2367]$`, m)

world_writable(m) if regex.match(`(^|,)(o|a|ugo)[+=][rx]*w`, m)
''',
     PLAY + "    - name: place the config\n      ansible.builtin.copy:\n        src: app.conf\n        dest: /etc/app.conf\n        mode: \"0666\"\n",
     PLAY + "    - name: place the config\n      ansible.builtin.copy:\n        src: app.conf\n        dest: /etc/app.conf\n        mode: \"0640\"\n")

rule(A, "get-url-no-checksum", "iac.ansible.get-url-no-checksum", "low",
     "Ansible get_url has no checksum",
     "A `get_url` task does not set `checksum`. The module cannot tell a changed or tampered file from the one that was reviewed.",
     "Set `checksum: sha256:<digest>` of the reviewed file.",
     "ansible", '''
deny contains res if {
	some t in input.ansible_tasks
	t.module == "get_url"
	not t.args.checksum
	res := {
		"msg": sprintf("task %s downloads without a checksum", [t.name]),
		"path": t.at,
	}
}
''',
     PLAY + "    - name: fetch the archive\n      ansible.builtin.get_url:\n        url: https://example.org/a.tgz\n        dest: /tmp/a.tgz\n",
     PLAY + "    - name: fetch the archive\n      ansible.builtin.get_url:\n        url: https://example.org/a.tgz\n        dest: /tmp/a.tgz\n        checksum: sha256:0123456789abcdef\n")

rule(A, "sshd-root-login", "iac.ansible.sshd-root-login", "high",
     "Ansible task enables SSH root login",
     "A `lineinfile` task sets `PermitRootLogin yes` in the SSH daemon configuration. Attackers can then try the root password or key directly.",
     "Set `PermitRootLogin no` (or `prohibit-password`) and log in with a named account.",
     "ansible", '''
deny contains res if {
	some t in input.ansible_tasks
	t.module == "lineinfile"
	line := t.args.line
	is_string(line)
	regex.match(`^\\s*PermitRootLogin\\s+yes\\s*$`, line)
	res := {
		"msg": sprintf("task %s enables SSH root login", [t.name]),
		"path": array.concat(t.at, [t.key, "line"]),
	}
}
''',
     PLAY + "    - name: allow root\n      ansible.builtin.lineinfile:\n        path: /etc/ssh/sshd_config\n        line: PermitRootLogin yes\n",
     PLAY + "    - name: deny root\n      ansible.builtin.lineinfile:\n        path: /etc/ssh/sshd_config\n        line: PermitRootLogin no\n")

# ----------------------------------------------------------------------- ARM
R = "arm"


def arm(resources, extra=""):
    import json
    body = '{\n  "$schema": "https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#",\n  "contentVersion": "1.0.0.0",\n'
    body += extra
    body += '  "resources": ' + json.dumps(resources, indent=2).replace("\n", "\n  ") + "\n}\n"
    return body


def res(rtype, props, name="r1", api="2023-01-01", **kw):
    d = {"type": rtype, "apiVersion": api, "name": name, "location": "westeurope"}
    d.update(kw)
    d["properties"] = props
    return d


TYPE = '''
is_type(r, t) if {
	is_string(r.type)
	lower(r.type) == t
}
'''
ARM_RES = "iac.arm."
rule(R, "storage-https-off", "iac.arm.storage-https-off", "high",
     "Storage account allows plain HTTP",
     "A storage account sets `supportsHttpsTrafficOnly` to false. Requests can then use HTTP and send keys and data without encryption.",
     "Set `supportsHttpsTrafficOnly` to true.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.supportsHttpsTrafficOnly == false
	res := {
		"msg": sprintf("storage account %s allows HTTP", [r.name]),
		"path": array.concat(r.at, ["properties", "supportsHttpsTrafficOnly"]),
	}
}
''',
     arm([res("Microsoft.Storage/storageAccounts", {"supportsHttpsTrafficOnly": False}, "stor1")]),
     arm([res("Microsoft.Storage/storageAccounts", {"supportsHttpsTrafficOnly": True}, "stor1")]), "json")

rule(R, "storage-public-blob", "iac.arm.storage-public-blob", "high",
     "Storage account allows public blob access",
     "A storage account sets `allowBlobPublicAccess` to true. A container can then be made readable by anyone on the internet.",
     "Set `allowBlobPublicAccess` to false.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.allowBlobPublicAccess == true
	res := {
		"msg": sprintf("storage account %s allows public blobs", [r.name]),
		"path": array.concat(r.at, ["properties", "allowBlobPublicAccess"]),
	}
}
''',
     arm([res("Microsoft.Storage/storageAccounts", {"allowBlobPublicAccess": True}, "stor1")]),
     arm([res("Microsoft.Storage/storageAccounts", {"allowBlobPublicAccess": False}, "stor1")]), "json")

rule(R, "storage-old-tls", "iac.arm.storage-old-tls", "medium",
     "Storage account accepts TLS 1.0 or 1.1",
     "A storage account sets `minimumTlsVersion` to TLS1_0 or TLS1_1. These versions have known weaknesses and are retired.",
     "Set `minimumTlsVersion` to TLS1_2.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.storage/storageaccounts")
	r.properties.minimumTlsVersion in {"TLS1_0", "TLS1_1"}
	res := {
		"msg": sprintf("storage account %s accepts %s", [r.name, r.properties.minimumTlsVersion]),
		"path": array.concat(r.at, ["properties", "minimumTlsVersion"]),
	}
}
''',
     arm([res("Microsoft.Storage/storageAccounts", {"minimumTlsVersion": "TLS1_0"}, "stor1")]),
     arm([res("Microsoft.Storage/storageAccounts", {"minimumTlsVersion": "TLS1_2"}, "stor1")]), "json")

NSG_FAIL = {"access": "Allow", "direction": "Inbound", "protocol": "Tcp", "sourceAddressPrefix": "*",
            "sourcePortRange": "*", "destinationAddressPrefix": "*", "destinationPortRange": "22", "priority": 100}
NSG_PASS = dict(NSG_FAIL, sourceAddressPrefix="10.0.0.0/24")
rule(R, "nsg-open-admin-port", "iac.arm.nsg-open-admin-port", "critical",
     "Network security group opens SSH or RDP to the internet",
     "An inbound allow rule has the internet (`*`, `Internet`, `Any` or `0.0.0.0/0`) as the source and covers port 22 or 3389. Attackers can try passwords and exploits against the machine.",
     "Limit the source to your own address ranges, or use Azure Bastion.",
     "arm", TYPE + '''
sources := {"*", "internet", "any", "0.0.0.0/0"}

open_rule(p) if {
	lower(object.get(p, "access", "")) == "allow"
	lower(object.get(p, "direction", "")) == "inbound"
	any_source(p)
	some port in [22, 3389]
	covers(p, port)
}

any_source(p) if {
	s := object.get(p, "sourceAddressPrefix", "")
	is_string(s)
	lower(s) in sources
}

any_source(p) if {
	some s in object.get(p, "sourceAddressPrefixes", [])
	is_string(s)
	lower(s) in sources
}

covers(p, port) if {
	r := object.get(p, "destinationPortRange", "")
	in_range(r, port)
}

covers(p, port) if {
	some r in object.get(p, "destinationPortRanges", [])
	in_range(r, port)
}

in_range(r, _) if r == "*"

in_range(r, port) if {
	is_string(r)
	r == sprintf("%d", [port])
}

in_range(r, port) if {
	is_string(r)
	parts := split(r, "-")
	count(parts) == 2
	to_number(parts[0]) <= port
	port <= to_number(parts[1])
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.network/networksecuritygroups")
	some i, rule in object.get(object.get(r, "properties", {}), "securityRules", [])
	open_rule(object.get(rule, "properties", {}))
	res := {
		"msg": sprintf("network security group %s opens an admin port to the internet", [r.name]),
		"path": array.concat(r.at, ["properties", "securityRules", i]),
	}
}

deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.network/networksecuritygroups/securityrules")
	open_rule(object.get(r, "properties", {}))
	res := {
		"msg": sprintf("security rule %s opens an admin port to the internet", [r.name]),
		"path": r.at,
	}
}
''',
     arm([res("Microsoft.Network/networkSecurityGroups", {"securityRules": [{"name": "ssh", "properties": NSG_FAIL}]}, "nsg1")]),
     arm([res("Microsoft.Network/networkSecurityGroups", {"securityRules": [{"name": "ssh", "properties": NSG_PASS}]}, "nsg1")]), "json")

rule(R, "sql-firewall-open", "iac.arm.sql-firewall-open", "critical",
     "SQL server firewall allows every address",
     "A firewall rule on a SQL server spans 0.0.0.0 to 255.255.255.255. Every host on the internet can reach the database port.",
     "Allow only the address ranges of your own networks, or use private endpoints.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.sql/servers/firewallrules")
	r.properties.startIpAddress == "0.0.0.0"
	r.properties.endIpAddress == "255.255.255.255"
	res := {
		"msg": sprintf("firewall rule %s allows every address", [r.name]),
		"path": array.concat(r.at, ["properties"]),
	}
}
''',
     arm([res("Microsoft.Sql/servers/firewallRules", {"startIpAddress": "0.0.0.0", "endIpAddress": "255.255.255.255"}, "sql1/all")]),
     arm([res("Microsoft.Sql/servers/firewallRules", {"startIpAddress": "10.0.0.1", "endIpAddress": "10.0.0.20"}, "sql1/office")]), "json")

rule(R, "keyvault-no-purge-protection", "iac.arm.keyvault-no-purge-protection", "medium",
     "Key Vault has no purge protection",
     "A Key Vault does not set `enablePurgeProtection` to true. A deleted vault or secret can be purged at once, so a mistake or an attacker can destroy keys for good.",
     "Set `enablePurgeProtection` to true.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.keyvault/vaults")
	not r.properties.enablePurgeProtection == true
	res := {
		"msg": sprintf("key vault %s has no purge protection", [r.name]),
		"path": array.concat(r.at, ["properties", "enablePurgeProtection"]),
	}
}
''',
     arm([res("Microsoft.KeyVault/vaults", {"sku": {"family": "A", "name": "standard"}}, "kv1")]),
     arm([res("Microsoft.KeyVault/vaults", {"enablePurgeProtection": True}, "kv1")]), "json")

rule(R, "webapp-https-only-off", "iac.arm.webapp-https-only-off", "medium",
     "App Service does not require HTTPS",
     "A web app does not set `httpsOnly` to true. Clients can use HTTP, so cookies and tokens can cross the network in clear text.",
     "Set `httpsOnly` to true.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.web/sites")
	not r.properties.httpsOnly == true
	res := {
		"msg": sprintf("web app %s does not require HTTPS", [r.name]),
		"path": array.concat(r.at, ["properties", "httpsOnly"]),
	}
}
''',
     arm([res("Microsoft.Web/sites", {"serverFarmId": "farm1"}, "app1")]),
     arm([res("Microsoft.Web/sites", {"httpsOnly": True}, "app1")]), "json")

rule(R, "vm-password-auth", "iac.arm.vm-password-auth", "medium",
     "Linux VM allows password login",
     "A Linux virtual machine sets `disablePasswordAuthentication` to false. Passwords can be guessed, keys cannot.",
     "Set `disablePasswordAuthentication` to true and add an SSH public key.",
     "arm", TYPE + '''
deny contains res if {
	some r in input.arm_resources
	is_type(r, "microsoft.compute/virtualmachines")
	r.properties.osProfile.linuxConfiguration.disablePasswordAuthentication == false
	res := {
		"msg": sprintf("virtual machine %s allows password login", [r.name]),
		"path": array.concat(r.at, ["properties", "osProfile", "linuxConfiguration", "disablePasswordAuthentication"]),
	}
}
''',
     arm([res("Microsoft.Compute/virtualMachines", {"osProfile": {"linuxConfiguration": {"disablePasswordAuthentication": False}}}, "vm1")]),
     arm([res("Microsoft.Compute/virtualMachines", {"osProfile": {"linuxConfiguration": {"disablePasswordAuthentication": True}}}, "vm1")]), "json")

rule(R, "secure-param-default", "iac.arm.secure-param-default", "high",
     "Secure parameter has a literal default",
     "A parameter of type `securestring` or `secureObject` has a literal `defaultValue`. The secret is stored in the template, in version control.",
     "Remove the default, or generate it in the template (`[newGuid()]`), or read it from Key Vault.",
     "arm", '''
deny contains res if {
	some name, p in input.parameters
	is_string(p.type)
	lower(p.type) in {"securestring", "secureobject"}
	p.defaultValue != ""
	res := {
		"msg": sprintf("secure parameter %s has a literal default", [name]),
		"path": ["parameters", name, "defaultValue"],
	}
}
''',
     arm([], '  "parameters": {"adminPassword": {"type": "securestring", "defaultValue": "P@ssw0rd123"}},\n'),
     arm([], '  "parameters": {"adminPassword": {"type": "securestring"}, "other": {"type": "securestring", "defaultValue": "[newGuid()]"}},\n'), "json")

# -------------------------------------------------------------------- Pulumi
P = "pulumi"


def pul(body):
    return "name: demo\nruntime: yaml\nresources:\n" + body


rule(P, "s3-public-acl", "iac.pulumi.s3-public-acl", "high",
     "Pulumi S3 bucket has a public ACL",
     "An AWS S3 bucket or bucket ACL resource sets a public canned ACL (`public-read`, `public-read-write` or `authenticated-read`). Anyone, or any AWS user, can read the objects.",
     "Use the `private` ACL and grant access with bucket policies.",
     "pulumi", '''
deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "s3"
	r.kind in {"bucket", "bucketv2", "bucketacl", "bucketaclv2"}
	r.properties.acl in {"public-read", "public-read-write", "authenticated-read"}
	res := {
		"msg": sprintf("resource %s has the ACL %s", [r.name, r.properties.acl]),
		"path": array.concat(r.at, ["properties", "acl"]),
	}
}
''',
     pul("  site:\n    type: aws:s3/bucket:Bucket\n    properties:\n      acl: public-read\n"),
     pul("  site:\n    type: aws:s3/bucket:Bucket\n    properties:\n      acl: private\n"))

rule(P, "config-plain-secret", "iac.pulumi.config-plain-secret", "high",
     "Pulumi configuration holds a secret in plain text",
     "A configuration key that looks like a password, token or key has a plain value in a Pulumi project or stack file. Pulumi stores secrets encrypted (`pulumi config set --secret`).",
     "Set the value with `pulumi config set --secret`, so the file holds `secure: <ciphertext>`.",
     "pulumi", '''
deny contains res if {
	some c in input.pulumi_config
	not c.secure
	is_string(c.value)
	c.value != ""
	regex.match(`%s`, c.key)
	not regex.match(`%s`, c.key)
	res := {
		"msg": sprintf("configuration %%s has a plain value", [c.key]),
		"path": c.at,
	}
}
''' % (SECRET, SECRET_SKIP),
     "config:\n  aws:region: eu-west-1\n  demo:dbPassword: hunter2hunter2\n",
     "config:\n  aws:region: eu-west-1\n  demo:dbPassword:\n    secure: AAABAEXAMPLECIPHERTEXT\n")

rule(P, "sg-open-admin-port", "iac.pulumi.sg-open-admin-port", "critical",
     "Pulumi security group opens SSH or RDP to the internet",
     "An AWS security group ingress rule allows 0.0.0.0/0 or ::/0 on port 22 or 3389 (or on all ports). Attackers can try passwords and exploits against the machine.",
     "Limit `cidrBlocks` to your own address ranges, or use Session Manager.",
     "pulumi", '''
deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "ec2"
	r.kind == "securitygroup"
	some i, rule in object.get(r.properties, "ingress", [])
	world(rule)
	some port in [22, 3389]
	covers(rule, port)
	res := {
		"msg": sprintf("security group %s opens port %d to the internet", [r.name, port]),
		"path": array.concat(r.at, ["properties", "ingress", i]),
	}
}

world(rule) if "0.0.0.0/0" in object.get(rule, "cidrBlocks", [])

world(rule) if "::/0" in object.get(rule, "ipv6CidrBlocks", [])

covers(rule, _) if sprintf("%v", [object.get(rule, "protocol", "")]) == "-1"

covers(rule, port) if {
	object.get(rule, "fromPort", -1) <= port
	port <= object.get(rule, "toPort", -1)
}
''',
     pul("  sg:\n    type: aws:ec2/securityGroup:SecurityGroup\n    properties:\n      ingress:\n        - protocol: tcp\n          fromPort: 22\n          toPort: 22\n          cidrBlocks: [\"0.0.0.0/0\"]\n"),
     pul("  sg:\n    type: aws:ec2/securityGroup:SecurityGroup\n    properties:\n      ingress:\n        - protocol: tcp\n          fromPort: 22\n          toPort: 22\n          cidrBlocks: [\"10.0.0.0/8\"]\n"))

rule(P, "rds-public", "iac.pulumi.rds-public", "high",
     "Pulumi RDS instance is publicly accessible",
     "An AWS RDS instance sets `publiclyAccessible` to true. The database endpoint gets a public address.",
     "Set `publiclyAccessible` to false and reach the database from inside the VPC.",
     "pulumi", '''
deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "rds"
	r.kind == "instance"
	r.properties.publiclyAccessible == true
	res := {
		"msg": sprintf("database %s is publicly accessible", [r.name]),
		"path": array.concat(r.at, ["properties", "publiclyAccessible"]),
	}
}
''',
     pul("  db:\n    type: aws:rds/instance:Instance\n    properties:\n      engine: postgres\n      publiclyAccessible: true\n"),
     pul("  db:\n    type: aws:rds/instance:Instance\n    properties:\n      engine: postgres\n      publiclyAccessible: false\n"))

rule(P, "ebs-unencrypted", "iac.pulumi.ebs-unencrypted", "medium",
     "Pulumi EBS volume is not encrypted",
     "An AWS EBS volume sets `encrypted` to false. The data and the snapshots of the volume are stored unencrypted.",
     "Set `encrypted` to true and, if needed, a `kmsKeyId`.",
     "pulumi", '''
deny contains res if {
	some r in input.pulumi_resources
	r.provider == "aws"
	r.module == "ebs"
	r.kind == "volume"
	r.properties.encrypted == false
	res := {
		"msg": sprintf("volume %s is not encrypted", [r.name]),
		"path": array.concat(r.at, ["properties", "encrypted"]),
	}
}
''',
     pul("  vol:\n    type: aws:ebs/volume:Volume\n    properties:\n      availabilityZone: eu-west-1a\n      size: 20\n      encrypted: false\n"),
     pul("  vol:\n    type: aws:ebs/volume:Volume\n    properties:\n      availabilityZone: eu-west-1a\n      size: 20\n      encrypted: true\n"))

# ---------------------------------------------------------------- Serverless
S = "serverless"
SLS = "service: demo\nprovider:\n  name: aws\n  runtime: nodejs22.x\n"
rule(S, "iam-wildcard", "iac.sls.iam-wildcard", "high",
     "Serverless IAM statement allows every action on every resource",
     "An IAM role statement allows `*` actions on `*` resources. A flaw in any function then gives full control of the account.",
     "List only the actions and resource ARNs that the function needs.",
     "serverless", '''
statements contains {"path": ["provider", "iam", "role", "statements", i], "st": st} if {
	some i, st in input.provider.iam.role.statements
}

statements contains {"path": ["provider", "iamRoleStatements", i], "st": st} if {
	some i, st in input.provider.iamRoleStatements
}

statements contains {"path": ["functions", name, "iamRoleStatements", i], "st": st} if {
	some name, fn in input.functions
	some i, st in fn.iamRoleStatements
}

wild(v) if v == "*"

wild(v) if {
	is_array(v)
	"*" in v
}

deny contains res if {
	some s in statements
	object.get(s.st, "Effect", "Allow") == "Allow"
	wild(s.st.Action)
	wild(s.st.Resource)
	res := {
		"msg": "an IAM statement allows every action on every resource",
		"path": s.path,
	}
}
''',
     SLS + "  iam:\n    role:\n      statements:\n        - Effect: Allow\n          Action: '*'\n          Resource: '*'\nfunctions:\n  hello:\n    handler: handler.hello\n",
     SLS + "  iam:\n    role:\n      statements:\n        - Effect: Allow\n          Action:\n            - dynamodb:GetItem\n          Resource: arn:aws:dynamodb:eu-west-1:123456789012:table/items\nfunctions:\n  hello:\n    handler: handler.hello\n")

rule(S, "http-no-authorizer", "iac.sls.http-no-authorizer", "medium",
     "Serverless HTTP endpoint has no authorizer",
     "A function has an `http` event with no `authorizer` and no `private: true`. Anyone on the internet can call it.",
     "Add an `authorizer` (IAM, Cognito or a Lambda authorizer), or set `private: true` to require an API key.",
     "serverless", '''
deny contains res if {
	some name, fn in input.functions
	is_object(fn)
	some i, ev in object.get(fn, "events", [])
	h := ev.http
	is_object(h)
	not h.authorizer
	not h.private == true
	res := {
		"msg": sprintf("function %s has a public HTTP endpoint", [name]),
		"path": ["functions", name, "events", i, "http"],
	}
}
''',
     SLS + "functions:\n  hello:\n    handler: handler.hello\n    events:\n      - http:\n          path: hello\n          method: get\n",
     SLS + "functions:\n  hello:\n    handler: handler.hello\n    events:\n      - http:\n          path: hello\n          method: get\n          authorizer: aws_iam\n")

rule(S, "env-plain-secret", "iac.sls.env-plain-secret", "high",
     "Serverless environment variable holds a secret in plain text",
     "An environment variable that looks like a password, token or key has a literal value in `serverless.yml`. The value is stored in version control and in the function configuration.",
     "Read the value at deploy time from Secrets Manager or SSM (`${ssm:/path~true}`), or fetch it in the function.",
     "serverless", '''
env_vars contains {"name": k, "value": v, "path": ["provider", "environment", k]} if {
	some k, v in input.provider.environment
}

env_vars contains {"name": k, "value": v, "path": ["functions", name, "environment", k]} if {
	some name, fn in input.functions
	some k, v in fn.environment
}

deny contains res if {
	some e in env_vars
	is_string(e.value)
	e.value != ""
	not contains(e.value, "${")
	regex.match(`%s`, e.name)
	not regex.match(`%s`, e.name)
	res := {
		"msg": sprintf("environment variable %%s has a literal value", [e.name]),
		"path": e.path,
	}
}
''' % (SECRET, SECRET_SKIP),
     SLS + "  environment:\n    DB_PASSWORD: hunter2hunter2\nfunctions:\n  hello:\n    handler: handler.hello\n",
     SLS + "  environment:\n    DB_PASSWORD: ${ssm:/demo/db-password}\nfunctions:\n  hello:\n    handler: handler.hello\n")

rule(S, "cors-any-origin", "iac.sls.cors-any-origin", "medium",
     "Serverless HTTP endpoint allows every origin",
     "An `http` event sets `cors: true`, which allows every origin, or lists `*` as an origin. Any web page can then call the endpoint with the visitor's credentials.",
     "List the origins that need access under `cors.origins`.",
     "serverless", '''
any_origin(c) if c == true

any_origin(c) if {
	is_object(c)
	c.origin == "*"
}

any_origin(c) if {
	is_object(c)
	"*" in object.get(c, "origins", [])
}

deny contains res if {
	some name, fn in input.functions
	is_object(fn)
	some i, ev in object.get(fn, "events", [])
	c := ev.http.cors
	any_origin(c)
	res := {
		"msg": sprintf("function %s allows every origin", [name]),
		"path": ["functions", name, "events", i, "http", "cors"],
	}
}
''',
     SLS + "functions:\n  hello:\n    handler: handler.hello\n    events:\n      - http:\n          path: hello\n          method: get\n          authorizer: aws_iam\n          cors: true\n",
     SLS + "functions:\n  hello:\n    handler: handler.hello\n    events:\n      - http:\n          path: hello\n          method: get\n          authorizer: aws_iam\n          cors:\n            origins:\n              - https://app.example.org\n")

rule(S, "s3-public-acl", "iac.sls.s3-public-acl", "high",
     "Serverless resources define a public S3 bucket",
     "A bucket in the `resources` section has a public canned ACL (`PublicRead`, `PublicReadWrite` or `AuthenticatedRead`). Anyone can read the objects.",
     "Remove the `AccessControl` property, or set it to `Private`.",
     "serverless", '''
deny contains res if {
	some name, r in input.resources.Resources
	r.Type == "AWS::S3::Bucket"
	r.Properties.AccessControl in {"PublicRead", "PublicReadWrite", "AuthenticatedRead"}
	res := {
		"msg": sprintf("bucket %s has the ACL %s", [name, r.Properties.AccessControl]),
		"path": ["resources", "Resources", name, "Properties", "AccessControl"],
	}
}
''',
     SLS + "functions:\n  hello:\n    handler: handler.hello\nresources:\n  Resources:\n    Assets:\n      Type: AWS::S3::Bucket\n      Properties:\n        AccessControl: PublicRead\n",
     SLS + "functions:\n  hello:\n    handler: handler.hello\nresources:\n  Resources:\n    Assets:\n      Type: AWS::S3::Bucket\n      Properties:\n        AccessControl: Private\n")

rule(S, "runtime-end-of-life", "iac.sls.runtime-end-of-life", "medium",
     "Serverless function uses a runtime that Lambda no longer supports",
     "A function or the provider sets a Lambda runtime that has reached the end of support (such as `nodejs18.x`, `python3.8` or `go1.x`). It gets no security patches, and Lambda blocks new deployments of it.",
     "Move to a supported runtime and test the function.",
     "serverless", '''
old := `^(nodejs(\\d|1[0-8])(\\.\\w+)?|python(2\\.7|3\\.[0-8])|ruby2\\.\\d|dotnetcore.*|dotnet[56](\\.0)?|go1\\.x|java8|provided)$`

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
''',
     "service: demo\nprovider:\n  name: aws\n  runtime: nodejs18.x\nfunctions:\n  hello:\n    handler: handler.hello\n",
     SLS + "functions:\n  hello:\n    handler: handler.hello\n")

# ------------------------------------------------------------------- OpenAPI
O = "openapi"


def oas3(extra="", paths="paths:\n  /pets:\n    get:\n      responses:\n        '200':\n          description: ok\n"):
    return "openapi: 3.0.3\ninfo:\n  title: Pets\n  version: '1.0'\n" + extra + paths


OAS2 = "swagger: '2.0'\ninfo:\n  title: Pets\n  version: '1.0'\n"
rule(O, "operation-no-security", "iac.openapi.operation-no-security", "medium",
     "OpenAPI operation has no security requirement",
     "The API defines no global `security` and an operation has none of its own. Clients can call it without any authentication.",
     "Add a global `security` list, or a `security` list on the operation (an empty list marks a public operation on purpose).",
     "openapi", '''
methods := {"get", "put", "post", "delete", "options", "head", "patch", "trace"}

deny contains res if {
	count(object.get(input, "security", [])) == 0
	some p, item in input.paths
	is_object(item)
	some m, op in item
	lower(m) in methods
	is_object(op)
	not op.security
	res := {
		"msg": sprintf("%s %s has no security requirement", [upper(m), p]),
		"path": ["paths", p, m],
	}
}
''',
     oas3(),
     oas3("security:\n  - bearer: []\ncomponents:\n  securitySchemes:\n    bearer:\n      type: http\n      scheme: bearer\n"))

rule(O, "http-server", "iac.openapi.http-server", "medium",
     "OpenAPI server URL uses plain HTTP",
     "A server URL starts with `http://` (or a Swagger 2.0 `schemes` list has `http`). Requests and responses cross the network unencrypted.",
     "Use `https://` server URLs and list only `https` in `schemes`.",
     "openapi", '''
deny contains res if {
	some i, s in object.get(input, "servers", [])
	is_string(s.url)
	startswith(lower(s.url), "http://")
	not regex.match(`^http://(localhost|127\\.0\\.0\\.1|\\[::1\\])([:/]|$)`, lower(s.url))
	res := {
		"msg": sprintf("server %s uses HTTP", [s.url]),
		"path": ["servers", i, "url"],
	}
}

deny contains res if {
	some i, s in object.get(input, "schemes", [])
	lower(s) in {"http", "ws"}
	res := {
		"msg": "the API is offered over plain HTTP",
		"path": ["schemes", i],
	}
}
''',
     oas3("servers:\n  - url: http://api.example.org/v1\n"),
     oas3("servers:\n  - url: https://api.example.org/v1\n"))

SCHEMES = '''
schemes contains {"path": ["components", "securitySchemes", n], "s": s} if {
	some n, s in input.components.securitySchemes
	is_object(s)
}

schemes contains {"path": ["securityDefinitions", n], "s": s} if {
	some n, s in input.securityDefinitions
	is_object(s)
}
'''
SEC = "components:\n  securitySchemes:\n"
rule(O, "apikey-in-query", "iac.openapi.apikey-in-query", "medium",
     "OpenAPI API key travels in the query string",
     "An `apiKey` security scheme sends the key in the query string. URLs are kept in browser history, proxy logs and server logs, so the key leaks.",
     "Send the key in a header (`in: header`).",
     "openapi", SCHEMES + '''
deny contains res if {
	some x in schemes
	x.s.type == "apiKey"
	x.s.in == "query"
	res := {
		"msg": "an API key is sent in the query string",
		"path": array.concat(x.path, ["in"]),
	}
}
''',
     oas3(SEC + "    key:\n      type: apiKey\n      in: query\n      name: api_key\n"),
     oas3(SEC + "    key:\n      type: apiKey\n      in: header\n      name: X-Api-Key\n"))

rule(O, "basic-auth", "iac.openapi.basic-auth", "medium",
     "OpenAPI uses HTTP basic authentication",
     "A security scheme uses HTTP Basic. The client sends the user name and password with every request, and the password is only encoded, not protected.",
     "Use a token scheme (`bearer`, OAuth 2.0 or OpenID Connect) with short-lived tokens.",
     "openapi", SCHEMES + '''
deny contains res if {
	some x in schemes
	basic(x.s)
	res := {
		"msg": "the API uses basic authentication",
		"path": x.path,
	}
}

basic(s) if {
	s.type == "http"
	is_string(s.scheme)
	lower(s.scheme) == "basic"
}

basic(s) if s.type == "basic"
''',
     oas3(SEC + "    b:\n      type: http\n      scheme: basic\n"),
     oas3(SEC + "    b:\n      type: http\n      scheme: bearer\n"))

rule(O, "oauth-weak-flow", "iac.openapi.oauth-weak-flow", "medium",
     "OpenAPI OAuth 2.0 scheme uses the implicit or password flow",
     "An OAuth 2.0 scheme offers the implicit flow (tokens in the URL fragment) or the resource owner password flow (the client sees the password). Both are removed from the OAuth 2.0 security best practice.",
     "Use the authorization code flow with PKCE, or client credentials for services.",
     "openapi", SCHEMES + '''
deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	some flow in ["implicit", "password"]
	x.s.flows[flow]
	res := {
		"msg": sprintf("the OAuth 2.0 %s flow is offered", [flow]),
		"path": array.concat(x.path, ["flows", flow]),
	}
}

deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	x.s.flow in {"implicit", "password"}
	res := {
		"msg": sprintf("the OAuth 2.0 %s flow is offered", [x.s.flow]),
		"path": array.concat(x.path, ["flow"]),
	}
}
''',
     oas3(SEC + "    o:\n      type: oauth2\n      flows:\n        implicit:\n          authorizationUrl: https://auth.example.org/authorize\n          scopes: {}\n"),
     oas3(SEC + "    o:\n      type: oauth2\n      flows:\n        authorizationCode:\n          authorizationUrl: https://auth.example.org/authorize\n          tokenUrl: https://auth.example.org/token\n          scopes: {}\n"))

rule(O, "oauth-url-not-https", "iac.openapi.oauth-url-not-https", "high",
     "OpenAPI OAuth 2.0 URL does not use HTTPS",
     "An OAuth 2.0 `authorizationUrl`, `tokenUrl` or `refreshUrl` starts with `http://`. Codes, tokens and client secrets cross the network in clear text.",
     "Use `https://` URLs.",
     "openapi", SCHEMES + '''
deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	some key in ["authorizationUrl", "tokenUrl", "refreshUrl"]
	u := x.s[key]
	is_string(u)
	startswith(lower(u), "http://")
	res := {
		"msg": sprintf("%s is not HTTPS", [key]),
		"path": array.concat(x.path, [key]),
	}
}

deny contains res if {
	some x in schemes
	x.s.type == "oauth2"
	some flow, f in object.get(x.s, "flows", {})
	some key in ["authorizationUrl", "tokenUrl", "refreshUrl"]
	u := f[key]
	is_string(u)
	startswith(lower(u), "http://")
	res := {
		"msg": sprintf("%s is not HTTPS", [key]),
		"path": array.concat(x.path, ["flows", flow, key]),
	}
}
''',
     oas3(SEC + "    o:\n      type: oauth2\n      flows:\n        authorizationCode:\n          authorizationUrl: https://auth.example.org/authorize\n          tokenUrl: http://auth.example.org/token\n          scopes: {}\n"),
     oas3(SEC + "    o:\n      type: oauth2\n      flows:\n        authorizationCode:\n          authorizationUrl: https://auth.example.org/authorize\n          tokenUrl: https://auth.example.org/token\n          scopes: {}\n"))

# ---------------------------------------------------------------------- gRPC
G = "grpc"
HEAD = 'syntax = "proto3";\npackage demo.v1;\n'
rule(G, "sensitive-field-not-redacted", "iac.grpc.sensitive-field-not-redacted", "medium",
     "Protobuf message has a secret field that is not redacted",
     "A `string` or `bytes` field is named like a password, token or key and does not set `debug_redact = true`. Logging and debug output of the message then print the secret.",
     "Add `[debug_redact = true]` to the field, and keep the secret out of logs.",
     "grpc", '''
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
''',
     HEAD + "message Login {\n  string user = 1;\n  string password = 2;\n}\n",
     HEAD + "message Login {\n  string user = 1;\n  string password = 2 [debug_redact = true];\n  string token_type = 3;\n}\n", "proto")

rule(G, "enum-privileged-default", "iac.grpc.enum-privileged-default", "high",
     "Protobuf enum has a privileged value as its zero value",
     "An enum for a role, permission or access level has a privileged value (ADMIN, ROOT, OWNER, ALLOW, ALL) as value 0. In proto3 a missing field reads as 0, so a request without the field gets the privilege.",
     "Make value 0 an `UNSPECIFIED` or least-privilege value and check it on the server.",
     "grpc", '''
deny contains res if {
	some i, e in input.enums
	regex.match(`(?i)(role|permission|privilege|access|level|scope|grant)`, e.name)
	some j, v in e.values
	v.number == "0"
	regex.match(`(?i)^([a-z0-9]+_)*(admin|root|superuser|owner|all|full|allow|granted|privileged|sudo)$`, v.name)
	res := {
		"msg": sprintf("enum %s has the privileged zero value %s", [e.name, v.name]),
		"path": ["enums", i, "values", j],
	}
}
''',
     HEAD + "enum Role {\n  ROLE_ADMIN = 0;\n  ROLE_USER = 1;\n}\n",
     HEAD + "enum Role {\n  ROLE_UNSPECIFIED = 0;\n  ROLE_ADMIN = 1;\n  ROLE_USER = 2;\n}\n", "proto")

rule(G, "any-type-rpc", "iac.grpc.any-type-rpc", "low",
     "gRPC method takes or returns google.protobuf.Any",
     "A method uses `google.protobuf.Any` as its request or response type. The server must unpack a type chosen by the caller, so input validation cannot rely on the schema.",
     "Use a concrete message type, or a `oneof` of the types the method accepts.",
     "grpc", '''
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
''',
     HEAD + 'import "google/protobuf/any.proto";\nservice Echo {\n  rpc Send (google.protobuf.Any) returns (Reply);\n}\nmessage Reply {\n  string text = 1;\n}\n',
     HEAD + "service Echo {\n  rpc Send (Request) returns (Reply);\n}\nmessage Request {\n  string text = 1;\n}\nmessage Reply {\n  string text = 1;\n}\n", "proto")

rule(G, "missing-package", "iac.grpc.missing-package", "low",
     "Protobuf file has no package",
     "A file that defines messages or services has no `package`. Its names live in the global namespace and can clash with, or be confused with, the names of other files.",
     "Add a versioned `package`, for example `package acme.billing.v1;`.",
     "grpc", '''
deny contains res if {
	input.package == null
	count(input.messages) + count(input.services) > 0
	res := {
		"msg": "the file has no package",
		"path": [],
	}
}
''',
     'syntax = "proto3";\nmessage Ping {\n  string id = 1;\n}\n',
     HEAD + "message Ping {\n  string id = 1;\n}\n", "proto")

rule(G, "reflection-import", "iac.grpc.reflection-import", "low",
     "Protobuf file imports the gRPC reflection service",
     "The file imports the gRPC reflection definitions. A server that enables reflection tells every caller its full API, which helps an attacker map the service.",
     "Enable reflection only in development builds, and do not expose it on production listeners.",
     "grpc", '''
deny contains res if {
	some i, imp in input.imports
	contains(imp.path, "grpc/reflection/")
	res := {
		"msg": sprintf("imports %s", [imp.path]),
		"path": ["imports", i],
	}
}
''',
     HEAD + 'import "grpc/reflection/v1/reflection.proto";\n',
     HEAD + 'import "google/protobuf/empty.proto";\n', "proto")

# --------------------------------------------------------------- Crossplane
X = "crossplane"


def xp(group, kind, for_provider, name="demo"):
    out = f"apiVersion: {group}/v1beta1\nkind: {kind}\nmetadata:\n  name: {name}\nspec:\n  forProvider:\n"
    for k, v in for_provider.items():
        out += f"    {k}: {v}\n"
    return out


def pkg(image):
    return f"apiVersion: pkg.crossplane.io/v1\nkind: Provider\nmetadata:\n  name: provider-aws\nspec:\n  package: {image}\n"


rule(X, "package-not-pinned", "iac.crossplane.package-not-pinned", "medium",
     "Crossplane package has no version or uses latest",
     "A Provider, Configuration or Function package has no tag, or the tag is `latest`. The package runs in the cluster with cloud credentials, so a changed image runs new code with them.",
     "Pin the package to a version tag, or to a digest.",
     "crossplane", '''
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
''',
     pkg("xpkg.upbound.io/upbound/provider-aws-s3"),
     pkg("xpkg.upbound.io/upbound/provider-aws-s3:v1.14.0"))

rule(X, "s3-public-acl", "iac.crossplane.s3-public-acl", "high",
     "Crossplane S3 bucket has a public ACL",
     "An AWS S3 bucket or bucket ACL managed resource sets a public canned ACL (`public-read`, `public-read-write` or `authenticated-read`).",
     "Use the `private` ACL and grant access with bucket policies.",
     "crossplane", '''
deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "s3"
	r.kind in {"Bucket", "BucketACL"}
	r.for_provider.acl in {"public-read", "public-read-write", "authenticated-read"}
	res := {
		"msg": sprintf("%s %s has the ACL %s", [r.kind, r.name, r.for_provider.acl]),
		"path": array.concat(r.at, ["acl"]),
	}
}
''',
     xp("s3.aws.upbound.io", "BucketACL", {"acl": "public-read", "region": "eu-west-1"}),
     xp("s3.aws.upbound.io", "BucketACL", {"acl": "private", "region": "eu-west-1"}))

rule(X, "rds-public", "iac.crossplane.rds-public", "high",
     "Crossplane database is publicly accessible",
     "An AWS RDS managed resource sets `publiclyAccessible` to true. The database endpoint gets a public address.",
     "Set `publiclyAccessible` to false and reach the database from inside the VPC.",
     "crossplane", '''
deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "rds"
	r.kind in {"Instance", "DBInstance", "Cluster", "DBCluster"}
	r.for_provider.publiclyAccessible == true
	res := {
		"msg": sprintf("%s %s is publicly accessible", [r.kind, r.name]),
		"path": array.concat(r.at, ["publiclyAccessible"]),
	}
}
''',
     xp("rds.aws.upbound.io", "Instance", {"engine": "postgres", "publiclyAccessible": "true"}),
     xp("rds.aws.upbound.io", "Instance", {"engine": "postgres", "publiclyAccessible": "false"}))

rule(X, "rds-unencrypted", "iac.crossplane.rds-unencrypted", "high",
     "Crossplane database storage is not encrypted",
     "An AWS RDS managed resource sets `storageEncrypted` to false. The data and the snapshots are stored unencrypted.",
     "Set `storageEncrypted` to true.",
     "crossplane", '''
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
''',
     xp("rds.aws.upbound.io", "Instance", {"engine": "postgres", "storageEncrypted": "false"}),
     xp("rds.aws.upbound.io", "Instance", {"engine": "postgres", "storageEncrypted": "true"}))

rule(X, "sg-open-admin-port", "iac.crossplane.sg-open-admin-port", "critical",
     "Crossplane security group rule opens SSH or RDP to the internet",
     "An AWS security group ingress rule allows 0.0.0.0/0 or ::/0 on port 22 or 3389, or on all ports. Attackers can try passwords and exploits against the machine.",
     "Limit the CIDR blocks to your own address ranges.",
     "crossplane", '''
deny contains res if {
	some r in input.crossplane_resources
	r.provider == "aws"
	r.service == "ec2"
	r.kind == "SecurityGroupRule"
	r.for_provider.type == "ingress"
	world(r.for_provider)
	some port in [22, 3389]
	covers(r.for_provider, port)
	res := {
		"msg": sprintf("rule %s opens port %d to the internet", [r.name, port]),
		"path": r.at,
	}
}

world(p) if "0.0.0.0/0" in object.get(p, "cidrBlocks", [])

world(p) if "::/0" in object.get(p, "ipv6CidrBlocks", [])

covers(p, _) if sprintf("%v", [object.get(p, "protocol", "")]) == "-1"

covers(p, port) if {
	object.get(p, "fromPort", -1) <= port
	port <= object.get(p, "toPort", -1)
}
''',
     xp("ec2.aws.upbound.io", "SecurityGroupRule", {"type": "ingress", "protocol": "tcp", "fromPort": "22", "toPort": "22", "cidrBlocks": '["0.0.0.0/0"]'}),
     xp("ec2.aws.upbound.io", "SecurityGroupRule", {"type": "ingress", "protocol": "tcp", "fromPort": "22", "toPort": "22", "cidrBlocks": '["10.0.0.0/8"]'}))

# ------------------------------------------------------------------- Knative
K = "knative"


def kn(container, extra=""):
    return ("apiVersion: serving.knative.dev/v1\nkind: Service\nmetadata:\n  name: hello\nspec:\n  template:\n"
            + extra + "    spec:\n      containers:\n" + container)


rule(K, "image-not-pinned", "iac.knative.image-not-pinned", "medium",
     "Knative container image has no tag or uses latest",
     "A container image has no tag, or the tag is `latest`. The tag moves, so a new revision can run code that was never reviewed.",
     "Pin the image to a version tag, or to a digest.",
     "knative", '''
deny contains res if {
	some c in input.knative_containers
	img := c.container.image
	is_string(img)
	not contains(img, "@sha256:")
	not contains(img, "$")
	moving(img)
	res := {
		"msg": sprintf("image %s is not pinned", [img]),
		"path": array.concat(c.at, ["image"]),
	}
}

moving(img) if {
	parts := split(img, "/")
	not contains(parts[count(parts) - 1], ":")
}

moving(img) if endswith(img, ":latest")
''',
     kn("        - image: example.org/app:latest\n"),
     kn("        - image: example.org/app:1.4.2\n"))

rule(K, "privileged", "iac.knative.privileged", "high",
     "Knative container runs privileged",
     "A container sets `securityContext.privileged` to true. It gets every device and capability of the node.",
     "Remove `privileged`, or set it to false.",
     "knative", '''
deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.privileged == true
	res := {
		"msg": "a container runs privileged",
		"path": array.concat(c.at, ["securityContext", "privileged"]),
	}
}
''',
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            privileged: true\n"),
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            privileged: false\n"))

rule(K, "env-plain-secret", "iac.knative.env-plain-secret", "high",
     "Knative container sets a secret in an environment variable",
     "An environment variable that looks like a password, token or key has a literal `value`. The value is stored in version control and shows in the revision.",
     "Use `valueFrom.secretKeyRef` and keep the secret in a Kubernetes Secret.",
     "knative", '''
deny contains res if {
	some c in input.knative_containers
	some j, e in object.get(c.container, "env", [])
	is_string(e.value)
	e.value != ""
	not startswith(e.value, "$")
	regex.match(`%s`, e.name)
	not regex.match(`%s`, e.name)
	res := {
		"msg": sprintf("environment variable %%s has a literal value", [e.name]),
		"path": array.concat(c.at, ["env", j]),
	}
}
''' % (SECRET, SECRET_SKIP),
     kn("        - image: example.org/app:1.4.2\n          env:\n            - name: DB_PASSWORD\n              value: hunter2hunter2\n"),
     kn("        - image: example.org/app:1.4.2\n          env:\n            - name: DB_PASSWORD\n              valueFrom:\n                secretKeyRef:\n                  name: db\n                  key: password\n"))

rule(K, "runs-as-root", "iac.knative.runs-as-root", "medium",
     "Knative container runs as root",
     "A container sets `runAsUser: 0` or `runAsNonRoot: false`. A flaw in the service then gives root inside the container, which makes an escape easier.",
     "Set `runAsNonRoot: true` and a non-zero `runAsUser`.",
     "knative", '''
deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.runAsUser == 0
	res := {
		"msg": "a container runs as user 0",
		"path": array.concat(c.at, ["securityContext", "runAsUser"]),
	}
}

deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.runAsNonRoot == false
	res := {
		"msg": "a container allows running as root",
		"path": array.concat(c.at, ["securityContext", "runAsNonRoot"]),
	}
}
''',
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            runAsUser: 0\n"),
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            runAsNonRoot: true\n            runAsUser: 10001\n"))

rule(K, "privilege-escalation", "iac.knative.privilege-escalation", "medium",
     "Knative container allows privilege escalation",
     "A container sets `allowPrivilegeEscalation` to true. A process can gain more privileges than its parent, for example through a setuid binary.",
     "Set `allowPrivilegeEscalation` to false.",
     "knative", '''
deny contains res if {
	some c in input.knative_containers
	c.container.securityContext.allowPrivilegeEscalation == true
	res := {
		"msg": "a container allows privilege escalation",
		"path": array.concat(c.at, ["securityContext", "allowPrivilegeEscalation"]),
	}
}
''',
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            allowPrivilegeEscalation: true\n"),
     kn("        - image: example.org/app:1.4.2\n          securityContext:\n            allowPrivilegeEscalation: false\n"))

rule(K, "concurrency-unbounded", "iac.knative.concurrency-unbounded", "low",
     "Knative revision has unlimited concurrency",
     "`containerConcurrency: 0` lets one instance take any number of requests at once. A burst or a slow request pattern can exhaust the memory of the instance.",
     "Set a concurrency limit that the container can serve, for example 80.",
     "knative", '''
deny contains res if {
	input.kind in {"Service", "Configuration"}
	input.spec.template.spec.containerConcurrency == 0
	res := {
		"msg": "the revision has unlimited concurrency",
		"path": ["spec", "template", "spec", "containerConcurrency"],
	}
}
''',
     kn("        - image: example.org/app:1.4.2\n").replace("    spec:\n      containers:", "    spec:\n      containerConcurrency: 0\n      containers:"),
     kn("        - image: example.org/app:1.4.2\n").replace("    spec:\n      containers:", "    spec:\n      containerConcurrency: 80\n      containers:"))
