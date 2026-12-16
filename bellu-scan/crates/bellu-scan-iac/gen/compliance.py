"""Control mapping of the IaC Rule_Pack (Req 25.1, 25.6).

`controls(rule_id)` returns the `<framework>:<control>` tags of a rule. The
mapping is by topic: every topic names the NIST SP 800-53 Rev. 5 controls, PCI
DSS v4.0 requirements and SOC 2 (2017 TSC) criteria that address it. CIS
controls are listed per rule for the benchmarks written from here: CIS AWS
Foundations 1.4, CIS Docker 1.6 and CIS Kubernetes 1.8. A rule that matches
no topic and no CIS entry is not mapped. Original work, written from the
published framework documents.
"""
import re

# (pattern on the rule id, NIST, PCI-DSS, SOC2). First column is a regex that
# is searched in the rule id without the `iac.` prefix. Order does not matter:
# a rule takes the union of every topic it matches.
TOPICS = [
    # exposure to networks and the public
    (r"allows-all-(egress|ingress)|public|open|gke-not-private|internet|ingress|nsg-|firewall|authorized-(network|ranges)|network-default-allow|network-acls|default-allow|no-source-ranges|host-network|hostnetwork|host-port|node-port|external-ips|load-balancer|ssh-port|exposes-ssh|dind|ip-forwarding|vpc-sg|nacl|sg-",
     ["SC-7", "AC-4"], ["1.3", "1.4"], ["CC6.6"]),
    # access to data and permissions
    (r"public-access|public-acl|policy-wildcard|wildcard-principal|any-principal|iam-member-public|iam-binding-public|public-group|public-blobs|anonymous|any-user|all-authenticated|trust-wildcard|cross-tenant",
     ["AC-3", "AC-6"], ["7.2"], ["CC6.1", "CC6.3"]),
    (r"iam-(user|role|group|policy)|allows-all-(actions|resources)|allow-all-actions|primitive-role|wildcard|rbac|service-account|impersonation|role-definition|local-accounts|privileged|privilege|cluster-admin|system-masters|runs-as|root-access|root-user|user-root|may-run-as-root|notebook-root|capabilit|container-adds-|net-admin|dac-read|host-pid|permissions|admin-enabled|remote-debugging|serial-port|full-api-scope|workload-identity|gke-not-private|host-path|hostpid|hostipc|shareprocess|docker-socket|sys-|host-process|selinux|seccomp|apparmor|no-security-context|escalation|writable-root|sudo|setuid|proc-mount|propagation|sysctls|default-service-account|automount",
     ["AC-6", "CM-7"], ["7.2", "2.2"], ["CC6.1", "CC6.3"]),
    # encryption at rest
    (r"unencrypted|no-cmk|no-cmek|no-kms|-cmk|cmek|encryption-at-rest|rest-encryption|at-rest|sse-|sse$|-sse|tde|raw-key|no-encryption|not-encrypted|encryption-set|host-encryption|disk-encryption|double-encryption|node-encryption|no-encryption|secrets-encryption|infrastructure-encryption|ebs-device|device-unencrypted|results-unencrypted|not-kms|string-data|committed-with-data|secrets-not-encrypted",
     ["SC-28", "SC-12"], ["3.5"], ["CC6.1"]),
    # encryption in transit
    (r"http|tls|ssl|plaintext|transit|node-to-node|secure|ftps|ssh-port-keeps|ssl-redirect|ingress-no-tls|redis-non-ssl|non-ssl|iam-auth-token|auth-token",
     ["SC-8", "SC-13"], ["4.2"], ["CC6.7"]),
    # logging and monitoring
    (r"log|trac(e|ing)|monitor|retention|flow|audit|alert|metrics|guardduty|securitycenter|insights|scan-on-push|sampled",
     ["AU-2", "AU-12"], ["10.2"], ["CC7.2"]),
    # backup and recovery
    (r"backup|pitr|snapshot|versioning|deletion-protection|soft-delete|purge|single-az|replica|rotation-off|deletion-window",
     ["CP-9", "CP-10"], [], ["A1.2"]),
    # authentication and credentials
    (r"password|auth|mfa|key-auth|ssh-keys|os-login|credentials|secret|expiry|rotation|token|client-cert|no-identity|plain-secret|private-key|env-holds|arg-holds|user-data|custom-data|ad-admin|iam-database",
     ["IA-5", "IA-2"], ["8.3"], ["CC6.1"]),
    # patching and image supply
    (r"auto-upgrade|minor-upgrades|release-channel|auto-repair|latest|floating|unpinned|not-digest|not-pinned|apt-update|apt-upgrade|mutable-tags|curl-pipe|add-remote|add-instead|old-tls-legacy|azure-policy|gha-unsecure|injection|eval-untrusted|checkout",
     ["SI-2", "CM-2"], ["6.3"], ["CC7.1"]),
    # resource limits
    (r"no-cpu-limit|no-memory-limit|emptydir-without-limit",
     ["SC-6"], [], ["A1.1"]),
    # secure defaults not covered above
    (r"imds|imdsv1|http2|os-login|shielded|secure-boot|vtpm|integrity-monitoring|dnssec|network-policy|networkpolicy|default-vpc|default-namespace|in-default-namespace|enhanced-vpc|managed-vnet|waf|virtual|user-root|no-healthcheck|disabled|dns-|privileged-enforcement|pod-security|ip-alias|legacy-abac|default-node|default-service|deprecated",
     ["CM-6", "CM-7"], ["2.2"], ["CC7.1"]),
]

# CIS controls per rule (suffix after the provider prefix is not used: the
# whole rule id is the key).
CIS = {
    # CIS AWS Foundations Benchmark 1.4
    "iac.aws.cloudtrail-not-multi-region": ["AWS-3.1"],
    "iac.cfn.cloudtrail-single-region": ["AWS-3.1"],
    "iac.aws.cloudtrail-no-log-validation": ["AWS-3.2"],
    "iac.cfn.cloudtrail-no-log-validation": ["AWS-3.2"],
    "iac.aws.s3-no-access-logging": ["AWS-3.6"],
    "iac.cfn.s3-no-access-logging": ["AWS-3.6"],
    "iac.aws.cloudtrail-no-cmk": ["AWS-3.7"],
    "iac.cfn.cloudtrail-no-kms": ["AWS-3.7"],
    "iac.aws.kms-no-rotation": ["AWS-3.8"],
    "iac.cfn.kms-key-rotation-off": ["AWS-3.8"],
    "iac.aws.flow-log-not-all": ["AWS-3.9"],
    "iac.aws.s3-no-default-encryption": ["AWS-2.1.1"],
    "iac.cfn.s3-no-default-encryption": ["AWS-2.1.1"],
    "iac.aws.s3-block-public-acls-off": ["AWS-2.1.5"],
    "iac.aws.s3-ignore-public-acls-off": ["AWS-2.1.5"],
    "iac.aws.s3-block-public-policy-off": ["AWS-2.1.5"],
    "iac.aws.s3-restrict-public-buckets-off": ["AWS-2.1.5"],
    "iac.cfn.s3-block-public-acls-off": ["AWS-2.1.5"],
    "iac.cfn.s3-ignore-public-acls-off": ["AWS-2.1.5"],
    "iac.cfn.s3-block-public-policy-off": ["AWS-2.1.5"],
    "iac.cfn.s3-restrict-public-buckets-off": ["AWS-2.1.5"],
    "iac.aws.ebs-volume-unencrypted": ["AWS-2.2.1"],
    "iac.cfn.ebs-volume-unencrypted": ["AWS-2.2.1"],
    "iac.aws.rds-instance-unencrypted": ["AWS-2.3.1"],
    "iac.cfn.rds-instance-unencrypted": ["AWS-2.3.1"],
    "iac.aws.efs-unencrypted": ["AWS-2.4.1"],
    "iac.cfn.efs-unencrypted": ["AWS-2.4.1"],
    "iac.aws.nacl-rule-open-ingress": ["AWS-5.1"],
    "iac.cfn.nacl-entry-allows-any-ingress": ["AWS-5.1"],
    "iac.aws.sg-ingress-open-ipv4": ["AWS-5.2"],
    "iac.aws.sg-rule-ingress-open": ["AWS-5.2"],
    "iac.aws.vpc-sg-ingress-rule-open-ipv4": ["AWS-5.2"],
    "iac.cfn.sg-ingress-open-ipv4": ["AWS-5.2"],
    "iac.cfn.sg-ingress-rule-open-ipv4": ["AWS-5.2"],
    "iac.cfn.sg-ssh-open-to-internet": ["AWS-5.2"],
    "iac.cfn.sg-rdp-open-to-internet": ["AWS-5.2"],
    "iac.aws.sg-ingress-open-ipv6": ["AWS-5.3"],
    "iac.aws.vpc-sg-ingress-rule-open-ipv6": ["AWS-5.3"],
    "iac.cfn.sg-ingress-open-ipv6": ["AWS-5.3"],
    "iac.cfn.sg-ingress-rule-open-ipv6": ["AWS-5.3"],
    # CIS Docker Benchmark 1.6 (section 4, container images)
    "iac.docker.user-root-final-stage": ["DOCKER-4.1"],
    "iac.docker.no-healthcheck": ["DOCKER-4.6"],
    "iac.docker.apt-update-without-install": ["DOCKER-4.7"],
    "iac.docker.add-instead-of-copy": ["DOCKER-4.9"],
    "iac.docker.arg-holds-secret": ["DOCKER-4.10"],
    "iac.docker.env-holds-secret": ["DOCKER-4.10"],
    "iac.docker.copies-private-key": ["DOCKER-4.10"],
    "iac.docker.credentials-in-url": ["DOCKER-4.10"],
    # CIS Kubernetes Benchmark 1.8 (section 5, policies)
    "iac.k8s.rbac-binds-cluster-admin": ["K8S-5.1.1"],
    "iac.k8s.rbac-reads-secrets": ["K8S-5.1.2"],
    "iac.k8s.rbac-wildcard-verbs": ["K8S-5.1.3"],
    "iac.k8s.rbac-wildcard-resources": ["K8S-5.1.3"],
    "iac.k8s.rbac-wildcard-api-groups": ["K8S-5.1.3"],
    "iac.k8s.rbac-creates-pods": ["K8S-5.1.4"],
    "iac.k8s.pod-uses-default-service-account": ["K8S-5.1.5"],
    "iac.k8s.pod-automounts-service-account-token": ["K8S-5.1.6"],
    "iac.k8s.service-account-automounts-token": ["K8S-5.1.6"],
    "iac.k8s.rbac-binds-system-masters": ["K8S-5.1.7"],
    "iac.k8s.rbac-escalation-verbs": ["K8S-5.1.8"],
    "iac.k8s.rbac-creates-service-account-tokens": ["K8S-5.1.13"],
    "iac.k8s.rbac-edits-webhook-configs": ["K8S-5.1.12"],
    "iac.k8s.privileged-container": ["K8S-5.2.1"],
    "iac.k8s.pod-uses-hostpid": ["K8S-5.2.2"],
    "iac.k8s.pod-uses-hostipc": ["K8S-5.2.3"],
    "iac.k8s.pod-uses-hostnetwork": ["K8S-5.2.4"],
    "iac.k8s.container-allows-privilege-escalation": ["K8S-5.2.5"],
    "iac.k8s.container-may-run-as-root": ["K8S-5.2.6"],
    "iac.k8s.container-runs-as-uid-zero": ["K8S-5.2.6"],
    "iac.k8s.pod-runs-as-uid-zero": ["K8S-5.2.6"],
    "iac.k8s.container-adds-net-raw": ["K8S-5.2.7"],
    "iac.k8s.container-adds-all": ["K8S-5.2.8"],
    "iac.k8s.container-adds-extra-capabilities": ["K8S-5.2.8"],
    "iac.k8s.container-keeps-default-capabilities": ["K8S-5.2.9"],
    "iac.k8s.container-env-holds-secret": ["K8S-5.4.1"],
    "iac.k8s.networkpolicy-allows-all-ingress": ["K8S-5.3.2"],
    "iac.k8s.networkpolicy-allows-all-egress": ["K8S-5.3.2"],
    "iac.k8s.secret-plain-string-data": ["K8S-5.4.2"],
    "iac.k8s.workload-in-default-namespace": ["K8S-5.7.4"],
    "iac.k8s.container-no-security-context": ["K8S-5.7.3"],
    "iac.k8s.pod-no-security-context": ["K8S-5.7.3"],
    "iac.k8s.container-no-seccomp-profile": ["K8S-5.7.2"],
}

# Rules that match a topic by word but do not belong to it.
SKIP = {
    "iac.aws.sg-no-description",
    "iac.aws.ec2-no-detailed-monitoring",
    "iac.aws.rds-instance-no-snapshot-tags",
}
EXTRA = {}
EXTRA_PCI = {}
EXTRA_SOC2 = {}
# Rules that no topic covers well and that are not mapped on purpose:
#   labels, probes, requests, descriptions, package-manager cache and style.
NOT_MAPPED = re.compile(
    r"no-app-label|no-labels|sg-no-description|no-readiness|no-liveness|no-cpu-request|no-memory-request|"
    r"maintainer|multiple-(cmd|entrypoint)|workdir|cd-instead|recommends|no-cache|keeps-cache|yum-install|"
    r"copy-whole|stdin-open|zero-grace|pinned-to-node|single-replica|host-aliases|system-priority|"
    r"tags|chmod-world|detailed-monitoring|snapshot-tags|ci\.dind"
)

def controls(rid):
    """Sorted, distinct control tags of rule `rid`; empty if not mapped."""
    out = set()
    for c in CIS.get(rid, []):
        out.add("CIS:" + c)
    if not NOT_MAPPED.search(rid) and rid not in SKIP:
        name = rid[len("iac."):]
        for pat, nist, pci, soc in TOPICS:
            if re.search(pat, name):
                out.update("NIST-800-53:" + c for c in nist)
                out.update("PCI-DSS:" + c for c in pci)
                out.update("SOC2:" + c for c in soc)
    for c in EXTRA.get(rid, []):
        out.add("NIST-800-53:" + c)
    for c in EXTRA_PCI.get(rid, []):
        out.add("PCI-DSS:" + c)
    for c in EXTRA_SOC2.get(rid, []):
        out.add("SOC2:" + c)
    return sorted(out)
