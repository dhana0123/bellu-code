"""Kubernetes rules, written from the Kubernetes documentation (Pod Security
Standards, RBAC good practices, Service and Ingress references) and the CIS
Kubernetes Benchmark policy section. Original text and fixtures."""
import copy

import yaml

from lib import write_rule

IMG = "registry.example/app:1.0"


def dump(d):
    return yaml.safe_dump(d, sort_keys=False, default_flow_style=False)


def k(slug, sev, title, why, fix, body, fail, ok, kind="misconfiguration"):
    write_rule("kubernetes", slug, f"iac.k8s.{slug}", title, sev, f"{title}. {why}", fix, ["kubernetes"], body, dump(fail), dump(ok), "yaml", kind)


def pod(spec=None, containers=None, meta=None):
    s = {"containers": containers if containers is not None else [{"name": "app", "image": IMG}]}
    s.update(spec or {})
    m = {"name": "web"}
    m.update(meta or {})
    return {"apiVersion": "v1", "kind": "Pod", "metadata": m, "spec": s}


def ctr(extra=None):
    c = {"name": "app", "image": IMG}
    c.update(extra or {})
    return c


# ---- container level --------------------------------------------------------

def container_rule(slug, sev, title, why, fix, cond, fail_c, ok_c, fail_spec=None, ok_spec=None, kinds='["containers", "initContainers"]', helpers=""):
    body = f'''
{helpers}
deny contains res if {{
	some i, ps in input.pod_specs
	some kind in {kinds}
	some j, c in object.get(ps.spec, kind, [])
	sc := object.get(c, "securityContext", {{}})
{cond}
	res := {{
		"msg": sprintf("container %s: {title}", [c.name]),
		"path": ["pod_specs", i, "spec", kind, j],
	}}
}}
'''
    k(slug, sev, title, why, fix, body,
      pod(fail_spec, [ctr(fail_c)]), pod(ok_spec, [ctr(ok_c)]))


def cap_rule(cap):
    slug = f"container-adds-{cap.lower().replace('_', '-')}"
    container_rule(slug, "high", f"Container adds the {cap} capability", "The capability widens what a process in the container can do on the host.",
                   f"Remove {cap} from securityContext.capabilities.add.",
                   f'\tsome a in object.get(object.get(sc, "capabilities", {{}}), "add", [])\n\tupper(a) == "{cap}"',
                   {"securityContext": {"capabilities": {"add": [cap]}}}, {"securityContext": {"capabilities": {"drop": ["ALL"]}}})


def res_rule(slug, sev, section, field):
    container_rule(slug, sev, f"Container sets no {section} {field}", "Without it one container can starve others or be scheduled badly.",
                   f"Set resources.{section}.{field}.",
                   f'\tobject.get(object.get(object.get(c, "resources", {{}}), "{section}", {{}}), "{field}", null) == null',
                   {}, {"resources": {section: {field: "250m" if field == "cpu" else "128Mi"}}})


# ---- pod level --------------------------------------------------------------

def pod_rule(slug, sev, title, why, fix, cond, fail_spec, ok_spec):
    body = f'''
deny contains res if {{
	some i, ps in input.pod_specs
	spec := ps.spec
{cond}
	res := {{"msg": "{title}", "path": ["pod_specs", i, "spec"]}}
}}
'''
    k(slug, sev, title, why, fix, body, pod(fail_spec), pod(ok_spec))


# ---- document level ---------------------------------------------------------

def doc_rule(slug, sev, title, why, fix, kinds, cond, fail, ok, path='[]'):
    ks = "{" + ", ".join(f'"{x}"' for x in kinds) + "}"
    body = f'''
deny contains res if {{
	input.kind in {ks}
{cond}
	res := {{"msg": "{title}", "path": {path}}}
}}
'''
    k(slug, sev, title, why, fix, body, fail, ok)


def manifest(kind, spec=None, meta=None, api="v1", **top):
    m = {"name": "x"}
    m.update(meta or {})
    d = {"apiVersion": api, "kind": kind, "metadata": m}
    d.update(top)
    if spec is not None:
        d["spec"] = spec
    return d


def role(kind, rules):
    return {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": kind, "metadata": {"name": "r"}, "rules": rules}


def rbac_rule(slug, sev, title, why, fix, cond, fail_rule, ok_rule):
    for kind in ["Role", "ClusterRole"]:
        pass
    body = f'''
deny contains res if {{
	input.kind in {{"Role", "ClusterRole"}}
	some i, r in input.rules
{cond}
	res := {{"msg": "{title}", "path": ["rules", i]}}
}}
'''
    k(slug, sev, title, why, fix, body, role("ClusterRole", [fail_rule]), role("ClusterRole", [ok_rule]))


def has(field, vals):
    s = "{" + ", ".join(f'"{v}"' for v in vals) + "}"
    return f'\tsome x_{field} in r.{field}\n\tx_{field} in {s}\n'


def binding_rule(slug, sev, title, why, fix, cond, fail_extra, ok_extra):
    body = f'''
deny contains res if {{
	input.kind in {{"RoleBinding", "ClusterRoleBinding"}}
{cond}
	res := {{"msg": "{title}", "path": ["subjects"]}}
}}
'''
    def mk(extra):
        d = {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding", "metadata": {"name": "b"},
             "roleRef": {"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "view"},
             "subjects": [{"kind": "User", "name": "alice", "apiGroup": "rbac.authorization.k8s.io"}]}
        d.update(copy.deepcopy(extra))
        return d
    k(slug, sev, title, why, fix, body, mk(fail_extra), mk(ok_extra))


SECRET_RE = r"(?i)(password|passwd|secret|token|api_?key|private_?key)"
SAFE_SYSCTLS = '{"kernel.shm_rmid_forced", "net.ipv4.ip_local_port_range", "net.ipv4.ip_unprivileged_port_start", "net.ipv4.tcp_syncookies", "net.ipv4.ping_group_range"}'
WORKLOADS = ["Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob"]


def run():
    # ---- containers ----
    container_rule("container-allows-privilege-escalation", "medium", "Container allows privilege escalation",
                   "A process can gain more privileges than its parent.", "Set securityContext.allowPrivilegeEscalation to false.",
                   '\tobject.get(sc, "allowPrivilegeEscalation", true) != false', {}, {"securityContext": {"allowPrivilegeEscalation": False}})
    container_rule("container-runs-as-uid-zero", "high", "Container runs as UID 0", "A container breakout gives root on the host.",
                   "Set securityContext.runAsUser to a non-zero UID.", '\tsc.runAsUser == 0', {"securityContext": {"runAsUser": 0}}, {"securityContext": {"runAsUser": 10001}})
    container_rule("container-may-run-as-root", "medium", "Container is not required to run as non-root", "The image can start as root.",
                   "Set runAsNonRoot to true on the container or the pod.",
                   '\tobject.get(sc, "runAsNonRoot", null) != true\n\tobject.get(object.get(ps.spec, "securityContext", {}), "runAsNonRoot", null) != true',
                   {}, {"securityContext": {"runAsNonRoot": True}})
    container_rule("container-writable-root-filesystem", "medium", "Container root filesystem is writable", "Malware can change binaries inside the container.",
                   "Set securityContext.readOnlyRootFilesystem to true.", '\tobject.get(sc, "readOnlyRootFilesystem", false) != true',
                   {}, {"securityContext": {"readOnlyRootFilesystem": True}})
    for cap in ["SYS_ADMIN", "NET_ADMIN", "NET_RAW", "SYS_PTRACE", "SYS_MODULE", "SYS_RAWIO", "SYS_TIME", "DAC_READ_SEARCH", "ALL"]:
        cap_rule(cap)
    container_rule("container-adds-extra-capabilities", "medium", "Container adds capabilities beyond NET_BIND_SERVICE",
                   "Each added capability widens the attack surface.", "Add only NET_BIND_SERVICE, or nothing.",
                   '\tsome a in object.get(object.get(sc, "capabilities", {}), "add", [])\n\tupper(a) != "NET_BIND_SERVICE"',
                   {"securityContext": {"capabilities": {"add": ["CHOWN"]}}}, {"securityContext": {"capabilities": {"add": ["NET_BIND_SERVICE"]}}})
    container_rule("container-keeps-default-capabilities", "medium", "Container does not drop all capabilities",
                   "The default capability set is larger than most workloads need.", "Set securityContext.capabilities.drop to [ALL].",
                   '\tdropped := {upper(x) | some x in object.get(object.get(sc, "capabilities", {}), "drop", [])}\n\tnot "ALL" in dropped',
                   {}, {"securityContext": {"capabilities": {"drop": ["ALL"]}}})
    container_rule("container-image-floating-tag", "medium", "Container image is untagged or uses latest", "A pull can return different content each time.",
                   "Pin the image to a version tag or digest.",
                   '\tnot contains(c.image, "@")\n\tfloating(c.image)',
                   {"image": "registry.example/app"}, {"image": IMG},
                   helpers='floating(img) if not regex.match(`:[^/:]+$`, img)\n\nfloating(img) if endswith(img, ":latest")\n')
    container_rule("container-image-not-digest-pinned", "low", "Container image is not pinned by digest", "A tag can be moved to different content.",
                   "Reference the image by @sha256 digest.", '\tnot contains(c.image, "@sha256:")',
                   {}, {"image": "registry.example/app@sha256:" + "a" * 64})
    res_rule("container-no-cpu-limit", "low", "limits", "cpu")
    res_rule("container-no-memory-limit", "medium", "limits", "memory")
    res_rule("container-no-cpu-request", "low", "requests", "cpu")
    res_rule("container-no-memory-request", "low", "requests", "memory")
    container_rule("container-no-liveness-probe", "low", "Container has no liveness probe", "A hung process is not restarted.", "Add a livenessProbe.",
                   '\tnot c.livenessProbe', {}, {"livenessProbe": {"httpGet": {"path": "/healthz", "port": 8080}}}, kinds='["containers"]')
    container_rule("container-no-readiness-probe", "low", "Container has no readiness probe", "Traffic reaches pods that are not ready.", "Add a readinessProbe.",
                   '\tnot c.readinessProbe', {}, {"readinessProbe": {"httpGet": {"path": "/ready", "port": 8080}}}, kinds='["containers"]')
    container_rule("container-uses-host-port", "medium", "Container binds a host port", "The pod is tied to one node and exposes a node port.",
                   "Use a Service instead of hostPort.", '\tsome p in object.get(c, "ports", [])\n\tp.hostPort',
                   {"ports": [{"containerPort": 80, "hostPort": 80}]}, {"ports": [{"containerPort": 80}]})
    container_rule("container-proc-mount-unmasked", "high", "Container uses an unmasked /proc", "Paths that the runtime hides become readable.",
                   "Remove securityContext.procMount or set it to Default.", '\tsc.procMount == "Unmasked"',
                   {"securityContext": {"procMount": "Unmasked"}}, {"securityContext": {"procMount": "Default"}})
    container_rule("container-seccomp-unconfined", "high", "Container disables seccomp", "System calls are not filtered.",
                   "Use seccompProfile type RuntimeDefault or Localhost.", '\tsc.seccompProfile.type == "Unconfined"',
                   {"securityContext": {"seccompProfile": {"type": "Unconfined"}}}, {"securityContext": {"seccompProfile": {"type": "RuntimeDefault"}}})
    container_rule("container-no-seccomp-profile", "low", "Container has no seccomp profile", "The runtime default may not apply.",
                   "Set seccompProfile.type to RuntimeDefault on the pod or container.",
                   '\tnot sc.seccompProfile\n\tnot ps.spec.securityContext.seccompProfile', {}, {"securityContext": {"seccompProfile": {"type": "RuntimeDefault"}}})
    container_rule("container-selinux-custom-type", "medium", "Container sets a custom SELinux type", "Custom types can disable container confinement.",
                   "Use container_t or leave the type unset.",
                   '\tt := object.get(object.get(sc, "seLinuxOptions", {}), "type", "")\n\tnot t in {"", "container_t", "container_init_t", "container_kvm_t"}',
                   {"securityContext": {"seLinuxOptions": {"type": "spc_t"}}}, {"securityContext": {"seLinuxOptions": {"type": "container_t"}}})
    container_rule("container-selinux-user-or-role", "medium", "Container sets an SELinux user or role", "Changing the user or role weakens confinement.",
                   "Leave seLinuxOptions.user and role unset.",
                   '\topts := object.get(sc, "seLinuxOptions", {})\n\tobject.get(opts, "user", "") != ""',
                   {"securityContext": {"seLinuxOptions": {"user": "system_u"}}}, {"securityContext": {"seLinuxOptions": {"level": "s0:c123,c456"}}})
    container_rule("container-env-holds-secret", "high", "Container sets a secret as a literal env value", "The value is stored in the manifest and the API.",
                   "Use valueFrom with a Secret reference.",
                   f'\tsome e in object.get(c, "env", [])\n\tregex.match(`{SECRET_RE}`, e.name)\n\tobject.get(e, "value", "") != ""',
                   {"env": [{"name": "DB_PASSWORD", "value": "hunter2"}]},
                   {"env": [{"name": "DB_PASSWORD", "valueFrom": {"secretKeyRef": {"name": "db", "key": "password"}}}]})
    container_rule("container-exposes-ssh-port", "medium", "Container exposes port 22", "An SSH daemon in a container adds a login path.",
                   "Remove the SSH port.", '\tsome p in object.get(c, "ports", [])\n\tp.containerPort == 22',
                   {"ports": [{"containerPort": 22}]}, {"ports": [{"containerPort": 8080}]})
    container_rule("container-mounts-docker-socket", "high", "Container mounts the Docker socket", "Access to the socket is root access on the host.",
                   "Do not mount the socket.", '\tsome m in object.get(c, "volumeMounts", [])\n\tcontains(m.mountPath, "docker.sock")',
                   {"volumeMounts": [{"name": "s", "mountPath": "/var/run/docker.sock"}]}, {"volumeMounts": [{"name": "d", "mountPath": "/data"}]})
    container_rule("container-bidirectional-mount-propagation", "high", "Container mount propagates to the host", "Mounts made in the container appear on the host.",
                   "Use HostToContainer or None.", '\tsome m in object.get(c, "volumeMounts", [])\n\tm.mountPropagation == "Bidirectional"',
                   {"volumeMounts": [{"name": "d", "mountPath": "/d", "mountPropagation": "Bidirectional"}]},
                   {"volumeMounts": [{"name": "d", "mountPath": "/d", "mountPropagation": "HostToContainer"}]})
    container_rule("container-low-uid", "low", "Container runs with a UID below 10000", "Low UIDs often match host system users.",
                   "Use a UID of 10000 or more.", '\tis_number(sc.runAsUser)\n\tsc.runAsUser > 0\n\tsc.runAsUser < 10000',
                   {"securityContext": {"runAsUser": 1000}}, {"securityContext": {"runAsUser": 10001}})
    container_rule("container-no-security-context", "low", "Container has no securityContext", "No hardening is applied.", "Add a securityContext.",
                   '\tnot c.securityContext', {}, {"securityContext": {"runAsNonRoot": True}})
    container_rule("container-stdin-open", "low", "Container keeps stdin open", "An attached terminal can interact with the process.", "Remove stdin.",
                   '\tc.stdin == true', {"stdin": True}, {"stdin": False})
    container_rule("container-windows-host-process", "high", "Container is a Windows HostProcess", "A HostProcess container runs directly on the host.",
                   "Do not set windowsOptions.hostProcess.", '\tsc.windowsOptions.hostProcess == true',
                   {"securityContext": {"windowsOptions": {"hostProcess": True}}}, {"securityContext": {"windowsOptions": {"hostProcess": False}}})
    # ---- pods ----
    for field, sev, label in [("hostNetwork", "high", "the host network"), ("hostPID", "high", "the host PID namespace"), ("hostIPC", "high", "the host IPC namespace"),
                              ("shareProcessNamespace", "medium", "one process namespace across containers")]:
        pod_rule(f"pod-uses-{field.lower()}", sev, f"Pod shares {label}", "The pod can see or reach host or neighbor processes.",
                 f"Remove {field}.", f'\tspec.{field} == true', {field: True}, {field: False})
    pod_rule("pod-host-path-volume", "medium", "Pod mounts a host path", "The pod can read or change files on the node.", "Use a PersistentVolumeClaim or emptyDir.",
             '\tsome v in object.get(spec, "volumes", [])\n\tv.hostPath', {"volumes": [{"name": "v", "hostPath": {"path": "/data"}}]},
             {"volumes": [{"name": "v", "emptyDir": {}}]})
    pod_rule("pod-host-path-sensitive", "high", "Pod mounts a sensitive host path", "The path gives access to node credentials or the container runtime.",
             "Do not mount system paths.",
             '\tsome v in object.get(spec, "volumes", [])\n\tregex.match(`^/$|^/(etc|proc|sys|root|boot|var/lib/kubelet|var/run|run)(/|$)`, v.hostPath.path)',
             {"volumes": [{"name": "v", "hostPath": {"path": "/etc"}}]}, {"volumes": [{"name": "v", "hostPath": {"path": "/mnt/data"}}]})
    pod_rule("pod-automounts-service-account-token", "medium", "Pod mounts the service account token", "A compromised pod can call the API server.",
             "Set automountServiceAccountToken to false.", '\tobject.get(spec, "automountServiceAccountToken", true) != false',
             {}, {"automountServiceAccountToken": False})
    pod_rule("pod-uses-default-service-account", "low", "Pod uses the default service account", "Permissions granted to the default account reach every pod.",
             "Create a dedicated service account.", '\tobject.get(spec, "serviceAccountName", "default") == "default"',
             {}, {"serviceAccountName": "web"})
    pod_rule("pod-unsafe-sysctls", "medium", "Pod sets unsafe sysctls", "Unsafe sysctls can affect the node or other pods.", "Use only the safe sysctls.",
             f'\tsome s in object.get(object.get(spec, "securityContext", {{}}), "sysctls", [])\n\tnot s.name in {SAFE_SYSCTLS}',
             {"securityContext": {"sysctls": [{"name": "kernel.msgmax", "value": "65536"}]}},
             {"securityContext": {"sysctls": [{"name": "net.ipv4.tcp_syncookies", "value": "1"}]}})
    pod_rule("pod-runs-as-uid-zero", "high", "Pod runs as UID 0", "A container breakout gives root on the host.", "Set securityContext.runAsUser to a non-zero UID.",
             '\tspec.securityContext.runAsUser == 0', {"securityContext": {"runAsUser": 0}}, {"securityContext": {"runAsUser": 10001}})
    pod_rule("pod-fsgroup-root", "medium", "Pod uses fsGroup 0", "Volumes become group-owned by root.", "Use a non-zero fsGroup.",
             '\tspec.securityContext.fsGroup == 0', {"securityContext": {"fsGroup": 0}}, {"securityContext": {"fsGroup": 20001}})
    pod_rule("pod-supplemental-group-root", "medium", "Pod adds the root group", "The process gets root group access to files.", "Remove group 0.",
             '\t0 in spec.securityContext.supplementalGroups', {"securityContext": {"supplementalGroups": [0]}}, {"securityContext": {"supplementalGroups": [20001]}})
    pod_rule("pod-seccomp-unconfined", "high", "Pod disables seccomp", "System calls are not filtered.", "Use RuntimeDefault.",
             '\tspec.securityContext.seccompProfile.type == "Unconfined"', {"securityContext": {"seccompProfile": {"type": "Unconfined"}}},
             {"securityContext": {"seccompProfile": {"type": "RuntimeDefault"}}})
    pod_rule("pod-pinned-to-node", "low", "Pod is pinned with nodeName", "Scheduling checks are skipped.", "Use nodeSelector or affinity.",
             '\tspec.nodeName', {"nodeName": "node-1"}, {"nodeSelector": {"disktype": "ssd"}})
    pod_rule("pod-no-security-context", "low", "Pod has no securityContext", "No pod-level hardening is applied.", "Add a securityContext.",
             '\tnot spec.securityContext', {}, {"securityContext": {"runAsNonRoot": True}})
    pod_rule("pod-system-priority-class", "medium", "Pod uses a system priority class", "It can evict regular workloads.", "Use a custom priority class.",
             '\tstartswith(object.get(spec, "priorityClassName", ""), "system-")', {"priorityClassName": "system-node-critical"}, {"priorityClassName": "batch"})
    pod_rule("pod-memory-emptydir-without-limit", "low", "Pod uses a memory-backed emptyDir without a size limit", "The volume can use all node memory.", "Set sizeLimit.",
             '\tsome v in object.get(spec, "volumes", [])\n\tv.emptyDir.medium == "Memory"\n\tnot v.emptyDir.sizeLimit',
             {"volumes": [{"name": "t", "emptyDir": {"medium": "Memory"}}]}, {"volumes": [{"name": "t", "emptyDir": {"medium": "Memory", "sizeLimit": "64Mi"}}]})
    pod_rule("pod-zero-grace-period", "low", "Pod has a zero termination grace period", "Processes are killed without cleanup.", "Use a grace period above zero.",
             '\tspec.terminationGracePeriodSeconds == 0', {"terminationGracePeriodSeconds": 0}, {"terminationGracePeriodSeconds": 30})
    pod_rule("pod-windows-host-process", "high", "Pod runs as a Windows HostProcess", "The pod runs directly on the host.", "Do not set hostProcess.",
             '\tspec.securityContext.windowsOptions.hostProcess == true', {"securityContext": {"windowsOptions": {"hostProcess": True}}},
             {"securityContext": {"windowsOptions": {"hostProcess": False}}})
    pod_rule("pod-host-aliases", "low", "Pod edits the hosts file", "Name resolution can be overridden.", "Use DNS instead of hostAliases.",
             '\tcount(object.get(spec, "hostAliases", [])) > 0', {"hostAliases": [{"ip": "10.0.0.1", "hostnames": ["db"]}]}, {})
    # ---- workload documents ----
    doc_rule("workload-in-default-namespace", "low", "Workload runs in the default namespace", "The default namespace gets no isolation or quotas.",
             "Set metadata.namespace.", WORKLOADS, '\tobject.get(input.metadata, "namespace", "default") == "default"',
             pod(), pod(meta={"namespace": "shop"}), '["metadata"]')
    doc_rule("deployment-single-replica", "low", "Deployment runs a single replica", "One failure causes downtime.", "Set replicas to 2 or more.",
             ["Deployment"], '\tinput.spec.replicas == 1',
             manifest("Deployment", {"replicas": 1, "template": {"spec": {"containers": [{"name": "a", "image": IMG}]}}}, api="apps/v1"),
             manifest("Deployment", {"replicas": 3, "template": {"spec": {"containers": [{"name": "a", "image": IMG}]}}}, api="apps/v1"), '["spec", "replicas"]')
    doc_rule("workload-no-app-label", "low", "Workload has no app label", "Services and policies cannot select it reliably.", "Add the app.kubernetes.io/name label.",
             WORKLOADS, '\tnot input.metadata.labels["app.kubernetes.io/name"]\n\tnot input.metadata.labels.app',
             pod(), pod(meta={"labels": {"app": "web"}}), '["metadata"]')
    body = '''
unconfined(annotations) if {
	some key, val in annotations
	startswith(key, "container.apparmor.security.beta.kubernetes.io/")
	val == "unconfined"
}

deny contains res if {
	input.kind in {"Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"}
	annotations := object.get(input.metadata, "annotations", {})
	unconfined(annotations)
	res := {"msg": "AppArmor is disabled", "path": ["metadata", "annotations"]}
}

deny contains res if {
	input.kind in {"Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job"}
	annotations := input.spec.template.metadata.annotations
	unconfined(annotations)
	res := {"msg": "AppArmor is disabled", "path": ["spec", "template", "metadata", "annotations"]}
}
'''
    k("workload-apparmor-unconfined", "high", "Workload disables AppArmor", "The container runs without a mandatory access control profile.",
      "Use runtime/default or a localhost profile.", body,
      pod(meta={"annotations": {"container.apparmor.security.beta.kubernetes.io/app": "unconfined"}}),
      pod(meta={"annotations": {"container.apparmor.security.beta.kubernetes.io/app": "runtime/default"}}))
    # ---- RBAC roles ----
    rbac_rule("rbac-wildcard-verbs", "high", "Role grants all verbs", "The subject can do anything to the listed resources.", "List the verbs needed.",
              '\t"*" in r.verbs', {"apiGroups": [""], "resources": ["pods"], "verbs": ["*"]}, {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]})
    rbac_rule("rbac-wildcard-resources", "high", "Role grants access to all resources", "The subject can reach every resource type.", "List the resources needed.",
              '\t"*" in r.resources', {"apiGroups": [""], "resources": ["*"], "verbs": ["get"]}, {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]})
    rbac_rule("rbac-wildcard-api-groups", "medium", "Role grants access to all API groups", "The role also covers future API groups.", "List the groups needed.",
              '\t"*" in r.apiGroups', {"apiGroups": ["*"], "resources": ["pods"], "verbs": ["get"]}, {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]})
    rbac_rule("rbac-reads-secrets", "medium", "Role can read secrets", "Secrets hold credentials.", "Limit access to named secrets.",
              has("resources", ["secrets", "*"]) + has("verbs", ["get", "*"]),
              {"apiGroups": [""], "resources": ["secrets"], "verbs": ["get"]}, {"apiGroups": [""], "resources": ["configmaps"], "verbs": ["get"]})
    rbac_rule("rbac-lists-secrets", "medium", "Role can list or watch secrets", "Listing returns every secret value in scope.", "Avoid list and watch on secrets.",
              has("resources", ["secrets", "*"]) + has("verbs", ["list", "watch", "*"]),
              {"apiGroups": [""], "resources": ["secrets"], "verbs": ["list"]}, {"apiGroups": [""], "resources": ["secrets"], "verbs": ["get"]})
    rbac_rule("rbac-creates-pods", "medium", "Role can create pods", "Pod creation allows running any image with chosen privileges.", "Limit pod creation to controllers.",
              has("resources", ["pods", "*"]) + has("verbs", ["create", "*"]),
              {"apiGroups": [""], "resources": ["pods"], "verbs": ["create"]}, {"apiGroups": [""], "resources": ["pods"], "verbs": ["get"]})
    rbac_rule("rbac-pods-exec", "high", "Role can run commands in pods", "Exec gives shell access to workloads.", "Remove pods/exec.",
              has("resources", ["pods/exec", "pods/attach", "*"]) + has("verbs", ["create", "get", "*"]),
              {"apiGroups": [""], "resources": ["pods/exec"], "verbs": ["create"]}, {"apiGroups": [""], "resources": ["pods/log"], "verbs": ["get"]})
    rbac_rule("rbac-escalation-verbs", "high", "Role can escalate, bind or impersonate", "These verbs bypass RBAC limits.", "Remove escalate, bind and impersonate.",
              has("verbs", ["escalate", "bind", "impersonate"]),
              {"apiGroups": ["rbac.authorization.k8s.io"], "resources": ["roles"], "verbs": ["escalate"]}, {"apiGroups": ["rbac.authorization.k8s.io"], "resources": ["roles"], "verbs": ["get"]})
    rbac_rule("rbac-nodes-proxy", "high", "Role can use the node proxy", "The node proxy reaches the kubelet API.", "Remove nodes/proxy.",
              has("resources", ["nodes/proxy"]),
              {"apiGroups": [""], "resources": ["nodes/proxy"], "verbs": ["get"]}, {"apiGroups": [""], "resources": ["nodes"], "verbs": ["get"]})
    rbac_rule("rbac-edits-rbac-objects", "high", "Role can change roles or bindings", "The subject can grant itself more access.", "Limit RBAC changes to administrators.",
              has("resources", ["roles", "clusterroles", "rolebindings", "clusterrolebindings"]) + has("verbs", ["create", "update", "patch", "*"]),
              {"apiGroups": ["rbac.authorization.k8s.io"], "resources": ["rolebindings"], "verbs": ["create"]},
              {"apiGroups": ["rbac.authorization.k8s.io"], "resources": ["rolebindings"], "verbs": ["get"]})
    rbac_rule("rbac-approves-csrs", "high", "Role can approve certificate requests", "Approved certificates can authenticate as other identities.", "Limit approval to administrators.",
              has("resources", ["certificatesigningrequests/approval"]),
              {"apiGroups": ["certificates.k8s.io"], "resources": ["certificatesigningrequests/approval"], "verbs": ["update"]},
              {"apiGroups": ["certificates.k8s.io"], "resources": ["certificatesigningrequests"], "verbs": ["get"]})
    rbac_rule("rbac-creates-service-account-tokens", "medium", "Role can mint service account tokens", "Tokens let the subject act as that account.", "Remove serviceaccounts/token.",
              has("resources", ["serviceaccounts/token"]) + has("verbs", ["create", "*"]),
              {"apiGroups": [""], "resources": ["serviceaccounts/token"], "verbs": ["create"]}, {"apiGroups": [""], "resources": ["serviceaccounts"], "verbs": ["get"]})
    rbac_rule("rbac-edits-webhook-configs", "high", "Role can change admission webhooks", "Webhooks can read or alter every API request.", "Limit webhook changes to administrators.",
              has("resources", ["mutatingwebhookconfigurations", "validatingwebhookconfigurations"]) + has("verbs", ["create", "update", "patch", "*"]),
              {"apiGroups": ["admissionregistration.k8s.io"], "resources": ["mutatingwebhookconfigurations"], "verbs": ["update"]},
              {"apiGroups": ["admissionregistration.k8s.io"], "resources": ["mutatingwebhookconfigurations"], "verbs": ["get"]})
    rbac_rule("rbac-creates-persistent-volumes", "medium", "Role can create persistent volumes", "A hostPath volume can expose node files.", "Limit volume creation to administrators.",
              has("resources", ["persistentvolumes"]) + has("verbs", ["create", "*"]),
              {"apiGroups": [""], "resources": ["persistentvolumes"], "verbs": ["create"]}, {"apiGroups": [""], "resources": ["persistentvolumes"], "verbs": ["get"]})
    # ---- RBAC bindings ----
    binding_rule("rbac-binds-cluster-admin", "high", "Binding grants cluster-admin", "The subjects get full control of the cluster.", "Bind a narrower role.",
                 '\tinput.roleRef.name == "cluster-admin"', {"roleRef": {"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "cluster-admin"}}, {})
    binding_rule("rbac-binds-anonymous", "critical", "Binding grants access to anonymous users", "Anyone without credentials gets the role.", "Remove the anonymous subject.",
                 '\tsome s in input.subjects\n\ts.name in {"system:anonymous", "system:unauthenticated"}',
                 {"subjects": [{"kind": "User", "name": "system:anonymous", "apiGroup": "rbac.authorization.k8s.io"}]}, {})
    binding_rule("rbac-binds-all-authenticated", "high", "Binding grants access to all authenticated users", "Every account in the cluster gets the role.", "Name specific subjects.",
                 '\tsome s in input.subjects\n\ts.name == "system:authenticated"',
                 {"subjects": [{"kind": "Group", "name": "system:authenticated", "apiGroup": "rbac.authorization.k8s.io"}]}, {})
    binding_rule("rbac-binds-default-service-account", "medium", "Binding grants access to the default service account", "Every pod without its own account gets the role.", "Use a dedicated service account.",
                 '\tsome s in input.subjects\n\ts.kind == "ServiceAccount"\n\ts.name == "default"',
                 {"subjects": [{"kind": "ServiceAccount", "name": "default", "namespace": "shop"}]}, {})
    binding_rule("rbac-binds-system-masters", "critical", "Binding grants the system:masters group", "The group bypasses all authorization.", "Remove the subject.",
                 '\tsome s in input.subjects\n\ts.name == "system:masters"',
                 {"subjects": [{"kind": "Group", "name": "system:masters", "apiGroup": "rbac.authorization.k8s.io"}]}, {})
    # ---- services, ingress, network policy ----
    svc = lambda **s: manifest("Service", {"selector": {"app": "web"}, "ports": [{"port": 80}], **s})
    doc_rule("service-load-balancer", "low", "Service is a public load balancer", "The service is reachable from outside the cluster.", "Use ClusterIP and an Ingress.",
             ["Service"], '\tinput.spec.type == "LoadBalancer"', svc(type="LoadBalancer"), svc(type="ClusterIP"), '["spec", "type"]')
    doc_rule("service-node-port", "low", "Service opens a node port", "The port is reachable on every node.", "Use ClusterIP and an Ingress.",
             ["Service"], '\tinput.spec.type == "NodePort"', svc(type="NodePort"), svc(type="ClusterIP"), '["spec", "type"]')
    doc_rule("service-external-ips", "medium", "Service sets external IPs", "External IPs allow traffic hijacking.", "Remove externalIPs.",
             ["Service"], '\tcount(object.get(input.spec, "externalIPs", [])) > 0', svc(externalIPs=["203.0.113.5"]), svc(), '["spec", "externalIPs"]')
    doc_rule("service-open-source-range", "high", "Load balancer accepts traffic from any address", "Anyone on the internet can connect.", "Restrict loadBalancerSourceRanges.",
             ["Service"], '\t"0.0.0.0/0" in input.spec.loadBalancerSourceRanges', svc(type="LoadBalancer", loadBalancerSourceRanges=["0.0.0.0/0"]),
             svc(type="LoadBalancer", loadBalancerSourceRanges=["10.0.0.0/8"]), '["spec", "loadBalancerSourceRanges"]')
    doc_rule("service-no-source-ranges", "medium", "Load balancer has no source ranges", "Any address can connect.", "Set loadBalancerSourceRanges.",
             ["Service"], '\tinput.spec.type == "LoadBalancer"\n\tcount(object.get(input.spec, "loadBalancerSourceRanges", [])) == 0',
             svc(type="LoadBalancer"), svc(type="LoadBalancer", loadBalancerSourceRanges=["10.0.0.0/8"]), '["spec"]')
    doc_rule("service-exposes-ssh", "medium", "Service exposes port 22", "An SSH daemon in a pod adds a login path.", "Remove the SSH port.",
             ["Service"], '\tsome p in input.spec.ports\n\tp.port == 22', manifest("Service", {"ports": [{"port": 22}]}), manifest("Service", {"ports": [{"port": 443}]}), '["spec", "ports"]')
    ing = lambda ann=None, tls=None: manifest("Ingress", {"rules": [{"host": "a.example.com"}], **({"tls": tls} if tls else {})},
                                              meta={"annotations": ann} if ann else None, api="networking.k8s.io/v1")
    doc_rule("ingress-no-tls", "medium", "Ingress has no TLS", "Traffic is not encrypted.", "Add spec.tls.",
             ["Ingress"], '\tcount(object.get(input.spec, "tls", [])) == 0', ing(), ing(tls=[{"hosts": ["a.example.com"], "secretName": "tls"}]), '["spec"]')
    doc_rule("ingress-ssl-redirect-off", "medium", "Ingress disables the HTTPS redirect", "Clients can stay on plain HTTP.", "Remove the ssl-redirect false annotation.",
             ["Ingress"], '\tinput.metadata.annotations["nginx.ingress.kubernetes.io/ssl-redirect"] == "false"',
             ing({"nginx.ingress.kubernetes.io/ssl-redirect": "false"}), ing({"nginx.ingress.kubernetes.io/ssl-redirect": "true"}), '["metadata", "annotations"]')
    doc_rule("ingress-snippet-annotation", "high", "Ingress injects raw configuration", "Snippet annotations allow code injection into the proxy.", "Remove the snippet annotation.",
             ["Ingress"], '\tsome key, _ in input.metadata.annotations\n\tregex.match(`(configuration|server|stream)-snippet$`, key)',
             ing({"nginx.ingress.kubernetes.io/configuration-snippet": "more_set_headers x;"}), ing({"nginx.ingress.kubernetes.io/rewrite-target": "/"}), '["metadata", "annotations"]')
    np = lambda spec: manifest("NetworkPolicy", {"podSelector": {}, **spec}, api="networking.k8s.io/v1")
    doc_rule("networkpolicy-allows-all-ingress", "medium", "Network policy allows all ingress", "Every source can reach the selected pods.", "List the allowed sources.",
             ["NetworkPolicy"], '\tsome rule in input.spec.ingress\n\tcount(rule) == 0', np({"policyTypes": ["Ingress"], "ingress": [{}]}),
             np({"policyTypes": ["Ingress"], "ingress": [{"from": [{"podSelector": {}}]}]}), '["spec", "ingress"]')
    doc_rule("networkpolicy-allows-all-egress", "low", "Network policy allows all egress", "The selected pods can reach any destination.", "List the allowed destinations.",
             ["NetworkPolicy"], '\tsome rule in input.spec.egress\n\tcount(rule) == 0', np({"policyTypes": ["Egress"], "egress": [{}]}),
             np({"policyTypes": ["Egress"], "egress": [{"to": [{"podSelector": {}}]}]}), '["spec", "egress"]')
    doc_rule("networkpolicy-open-cidr", "high", "Network policy allows any IPv4 address", "Anyone on the internet can reach the pods.", "Restrict the CIDR.",
             ["NetworkPolicy"], '\tsome rule in input.spec.ingress\n\tsome f in rule.from\n\tf.ipBlock.cidr == "0.0.0.0/0"',
             np({"ingress": [{"from": [{"ipBlock": {"cidr": "0.0.0.0/0"}}]}]}), np({"ingress": [{"from": [{"ipBlock": {"cidr": "10.0.0.0/8"}}]}]}), '["spec", "ingress"]')
    # ---- config & secrets ----
    doc_rule("configmap-secret-like-key", "medium", "ConfigMap holds a secret-like key", "ConfigMaps are not protected like Secrets.", "Move the value to a Secret.",
             ["ConfigMap"], f'\tsome key, _ in input.data\n\tregex.match(`{SECRET_RE}`, key)', manifest("ConfigMap", data={"db_password": "x"}), manifest("ConfigMap", data={"log_level": "info"}), '["data"]')
    doc_rule("secret-committed-with-data", "medium", "Secret manifest holds data", "Secret values in source control are exposed to everyone with access.", "Use an external secret store.",
             ["Secret"], '\tcount(object.get(input, "data", {})) > 0', manifest("Secret", data={"k": "dg=="}, type="Opaque"), manifest("Secret", type="Opaque"), '["data"]')
    doc_rule("secret-plain-string-data", "high", "Secret manifest holds plain text values", "The value is readable without decoding.", "Use an external secret store.",
             ["Secret"], '\tcount(object.get(input, "stringData", {})) > 0', manifest("Secret", stringData={"k": "v"}), manifest("Secret"), '["stringData"]')
    doc_rule("secret-service-account-token", "medium", "Secret holds a long-lived service account token", "Long-lived tokens never expire.", "Use the TokenRequest API.",
             ["Secret"], '\tinput.type == "kubernetes.io/service-account-token"', manifest("Secret", type="kubernetes.io/service-account-token"), manifest("Secret", type="Opaque"), '["type"]')
    doc_rule("secret-not-immutable", "info", "Secret is not immutable", "A mutable Secret can be changed after rollout.", "Set immutable: true.",
             ["Secret"], '\tobject.get(input, "immutable", false) != true', manifest("Secret", type="Opaque"), manifest("Secret", type="Opaque", immutable=True), '[]')
    # ---- other kinds ----
    psp = lambda **s: manifest("PodSecurityPolicy", s, api="policy/v1beta1")
    doc_rule("psp-allows-privileged", "high", "Pod security policy allows privileged containers", "Privileged containers have host-level access.", "Set privileged to false.",
             ["PodSecurityPolicy"], '\tinput.spec.privileged == true', psp(privileged=True), psp(privileged=False), '["spec", "privileged"]')
    doc_rule("psp-allows-privilege-escalation", "medium", "Pod security policy allows privilege escalation", "Processes can gain more privileges.", "Set allowPrivilegeEscalation to false.",
             ["PodSecurityPolicy"], '\tobject.get(input.spec, "allowPrivilegeEscalation", true) != false', psp(), psp(allowPrivilegeEscalation=False), '["spec"]')
    doc_rule("psp-allows-host-network", "high", "Pod security policy allows the host network", "Pods can reach node-local services.", "Set hostNetwork to false.",
             ["PodSecurityPolicy"], '\tinput.spec.hostNetwork == true', psp(hostNetwork=True), psp(hostNetwork=False), '["spec", "hostNetwork"]')
    doc_rule("psp-allows-host-pid", "high", "Pod security policy allows the host PID namespace", "Pods can see host processes.", "Set hostPID to false.",
             ["PodSecurityPolicy"], '\tinput.spec.hostPID == true', psp(hostPID=True), psp(hostPID=False), '["spec", "hostPID"]')
    doc_rule("psp-allows-any-user", "high", "Pod security policy allows any user", "Containers can run as root.", "Use MustRunAsNonRoot.",
             ["PodSecurityPolicy"], '\tinput.spec.runAsUser.rule == "RunAsAny"', psp(runAsUser={"rule": "RunAsAny"}), psp(runAsUser={"rule": "MustRunAsNonRoot"}), '["spec", "runAsUser"]')
    doc_rule("psp-allows-all-volumes", "medium", "Pod security policy allows every volume type", "Pods can mount host paths.", "List the allowed volume types.",
             ["PodSecurityPolicy"], '\t"*" in input.spec.volumes', psp(volumes=["*"]), psp(volumes=["configMap", "secret"]), '["spec", "volumes"]')
    doc_rule("namespace-no-pod-security-label", "medium", "Namespace sets no Pod Security enforcement", "Privileged pods can run in the namespace.", "Add the pod-security.kubernetes.io/enforce label.",
             ["Namespace"], '\tnot input.metadata.labels["pod-security.kubernetes.io/enforce"]', manifest("Namespace"),
             manifest("Namespace", meta={"labels": {"pod-security.kubernetes.io/enforce": "restricted"}}), '["metadata"]')
    doc_rule("namespace-privileged-enforcement", "high", "Namespace enforces the privileged profile", "Every pod is allowed.", "Use baseline or restricted.",
             ["Namespace"], '\tinput.metadata.labels["pod-security.kubernetes.io/enforce"] == "privileged"',
             manifest("Namespace", meta={"labels": {"pod-security.kubernetes.io/enforce": "privileged"}}),
             manifest("Namespace", meta={"labels": {"pod-security.kubernetes.io/enforce": "baseline"}}), '["metadata", "labels"]')
    doc_rule("persistent-volume-host-path", "high", "Persistent volume uses a host path", "The volume exposes node files.", "Use a network or CSI volume.",
             ["PersistentVolume"], '\tinput.spec.hostPath', manifest("PersistentVolume", {"hostPath": {"path": "/data"}}),
             manifest("PersistentVolume", {"csi": {"driver": "ebs.csi.aws.com", "volumeHandle": "vol-1"}}), '["spec", "hostPath"]')
    doc_rule("service-account-automounts-token", "medium", "Service account mounts its token by default", "Every pod using the account gets an API credential.", "Set automountServiceAccountToken to false.",
             ["ServiceAccount"], '\tobject.get(input, "automountServiceAccountToken", true) != false', manifest("ServiceAccount"),
             manifest("ServiceAccount", automountServiceAccountToken=False), '[]')
