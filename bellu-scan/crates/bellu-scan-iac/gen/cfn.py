"""CloudFormation cloud rules, written from AWS service documentation (the
resource property references) and the CIS AWS Foundations Benchmark topics.
Original text and fixtures. Rules read the shared resource shape
(`type`, `address`, `attributes`) the CloudFormation loader produces, so they
select on `AWS::<Service>::<Resource>` types and PascalCase properties."""
import copy
import json
from lib import write_rule, q
from tf import (Eq, NotTrue, NotFalse, Absent, Present, Falsy, NotIn, Lt, Gt, Re,
                clauses, lit, rego_set)

DIR = "cloudformation"


# ---- YAML emitter -----------------------------------------------------------
def scalar(v):
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return str(v)
    return json.dumps(v)


def yaml_lines(v, ind):
    pad = "  " * ind
    out = []
    if isinstance(v, dict):
        if not v:
            return [pad + "{}"]
        for k, x in v.items():
            if isinstance(x, (dict, list)) and x:
                out.append(f"{pad}{k}:")
                out.extend(yaml_lines(x, ind + 1))
            elif isinstance(x, (dict, list)):
                out.append(f"{pad}{k}: {'{}' if isinstance(x, dict) else '[]'}")
            else:
                out.append(f"{pad}{k}: {scalar(x)}")
    elif isinstance(v, list):
        for x in v:
            if isinstance(x, dict) and x:
                sub = yaml_lines(x, ind + 1)
                sub[0] = pad + "- " + sub[0].lstrip()
                out.extend(sub)
            elif isinstance(x, (dict, list)):
                out.append(f"{pad}- {'{}' if isinstance(x, dict) else '[]'}")
            else:
                out.append(f"{pad}- {scalar(x)}")
    return out


def template(rtype, props, name="Main"):
    body = {"AWSTemplateFormatVersion": "2010-09-09",
            "Resources": {name: {"Type": rtype, "Properties": props}}}
    return "\n".join(yaml_lines(body, 0)) + "\n"


def set_path(d, path, value):
    """Set `A[].B.C` in nested dicts; `[]` is a one-element list of objects,
    a trailing `[*]` sets a list value."""
    segs = path.split(".")
    cur = d
    for i, seg in enumerate(segs):
        last = i == len(segs) - 1
        if seg.endswith("[*]"):
            assert last, path
            cur[seg[:-3]] = value if isinstance(value, list) else [value]
            return
        if seg.endswith("[]"):
            key = seg[:-2]
            lst = cur.get(key)
            if lst is None:
                lst = [{}]
                cur[key] = lst
            if last:
                if isinstance(value, dict):
                    lst[0].update(value)
                return
            cur = lst[0]
        elif last:
            cur[seg] = value
        else:
            cur = cur.setdefault(seg, {})


def fixtures(row):
    c = row["conds"][0]
    rtype = row["types"][0]
    f, o = {}, {}
    for a, vs in row["when"]:
        f[a] = vs[0]
        o[a] = vs[0]
    for k, v in row["extra"].items():
        f[k] = copy.deepcopy(v)
        o[k] = copy.deepcopy(v)
    k = c.kind
    if k == "eq":
        set_path(f, c.path, c.kw["bad"][0]); set_path(o, c.path, c.kw["ok"])
    elif k in ("nottrue", "falsy"):
        set_path(f, c.path, False); set_path(o, c.path, True)
    elif k == "notfalse":
        set_path(f, c.path, True); set_path(o, c.path, False)
    elif k == "absent":
        set_path(o, c.path, c.kw["ok"])
    elif k == "present":
        set_path(f, c.path, c.kw["fail"])
        if c.kw["ok"] is not None:
            set_path(o, c.path, c.kw["ok"])
    elif k in ("notin", "lt", "gt", "re"):
        set_path(f, c.path, c.kw["fail"] if k != "notin" else c.kw["fail"])
        set_path(o, c.path, c.kw["ok"])
    else:
        raise ValueError(k)
    return template(rtype, f), template(rtype, o)


def emit(slug, sev, rtype, title, why, fix, *conds, when=(), extra=None, kind="misconfiguration"):
    types = rtype if isinstance(rtype, list) else [rtype]
    gate = (f'\tinput.type == {lit(types[0])}\n' if len(types) == 1
            else f'\tinput.type in {rego_set(types)}\n')
    row = dict(types=types, gate=gate, title=title, conds=list(conds), when=list(when), extra=extra or {})
    fail, ok = fixtures(row)
    write_rule(DIR, slug, f"iac.cfn.{slug}", title, sev, f"{title}. {why}", fix,
               ["cloudformation"], clauses(row), fail, ok, "yaml", kind)


def custom(slug, sev, title, why, fix, body, fail, ok):
    write_rule(DIR, slug, f"iac.cfn.{slug}", title, sev, f"{title}. {why}", fix,
               ["cloudformation"], body, fail, ok, "yaml")


def stmt_rule(slug, sev, title, why, fix, types, doc_attr, cond):
    """Policy statements (`Statement` list of objects). `cond` is Rego over `st`."""
    gate = (f'input.type == {lit(types[0])}' if len(types) == 1 else f'input.type in {rego_set(types)}')
    body = (f'deny contains res if {{\n\t{gate}\n\tnot input.unknown_keys[{lit(doc_attr)}]\n'
            f'\tsome st in input.attributes.{doc_attr}.Statement\n\tst.Effect == "Allow"\n{cond}'
            f'\tres := {{"msg": sprintf("%s: %s", [input.address, {lit(title)}])}}\n}}\n')
    return body


def run():
    S3, EC2SG = "AWS::S3::Bucket", "AWS::EC2::SecurityGroup"
    # ---- S3 ----
    emit("s3-public-access-control", "high", S3, "S3 bucket has a public canned ACL",
         "A public ACL exposes bucket objects to the internet.", "Set AccessControl to Private and grant access through policies.",
         Eq("AccessControl", ["PublicRead", "PublicReadWrite", "AuthenticatedRead"], "Private"))
    emit("s3-versioning-off", "low", S3, "S3 bucket versioning is not enabled",
         "Without versioning, overwritten or deleted objects cannot be recovered.", "Set VersioningConfiguration.Status to Enabled.",
         NotIn("VersioningConfiguration.Status", ["Enabled"], "Suspended", absent_fails=True, ok="Enabled"))
    emit("s3-no-access-logging", "low", S3, "S3 bucket has no access logging",
         "Without access logs, requests to the bucket cannot be audited.", "Add a LoggingConfiguration with a destination bucket.",
         Absent("LoggingConfiguration", {"DestinationBucketName": "logs"}))
    emit("s3-no-default-encryption", "high", S3, "S3 bucket has no default encryption",
         "Objects written without an encryption header are stored unencrypted.", "Add a BucketEncryption property.",
         Absent("BucketEncryption", {"ServerSideEncryptionConfiguration": [{"ServerSideEncryptionByDefault": {"SSEAlgorithm": "aws:kms"}}]}))
    emit("s3-encryption-not-kms", "low", S3, "S3 bucket encryption does not use a KMS key",
         "SSE-S3 keys give no per-key access control or audit trail.", "Use SSEAlgorithm aws:kms with a customer managed key.",
         NotIn("BucketEncryption.ServerSideEncryptionConfiguration[].ServerSideEncryptionByDefault.SSEAlgorithm",
               ["aws:kms", "aws:kms:dsse"], "AES256"))
    for attr in ["BlockPublicAcls", "BlockPublicPolicy", "IgnorePublicAcls", "RestrictPublicBuckets"]:
        slug = "s3-" + "".join("-" + ch.lower() if ch.isupper() else ch for ch in attr).lstrip("-") + "-off"
        emit(slug, "high", S3, f"S3 public access block does not set {attr}",
             "Without this setting public ACLs or policies can expose the bucket.", f"Set PublicAccessBlockConfiguration.{attr} to true.",
             NotTrue(f"PublicAccessBlockConfiguration.{attr}"))
    ok_stmt = [{"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "Action": "s3:GetObject", "Resource": "*"}]
    bad_stmt = [{"Effect": "Allow", "Principal": "*", "Action": "s3:GetObject", "Resource": "*"}]
    custom("s3-policy-wildcard-principal", "high", "S3 bucket policy allows a wildcard principal",
           "A wildcard principal lets any AWS account, or anyone, use the bucket.", "Name the accounts or roles that need access.",
           stmt_rule("", "", "S3 bucket policy allows a wildcard principal", "", "", ["AWS::S3::BucketPolicy"], "PolicyDocument",
                     '\tst.Principal in {"*", {"AWS": "*"}}\n'),
           template("AWS::S3::BucketPolicy", {"Bucket": "b", "PolicyDocument": {"Statement": bad_stmt}}),
           template("AWS::S3::BucketPolicy", {"Bucket": "b", "PolicyDocument": {"Statement": ok_stmt}}))
    # ---- IAM ----
    iam_types = ["AWS::IAM::Policy", "AWS::IAM::ManagedPolicy"]
    iam_bad = [{"Effect": "Allow", "Action": "*", "Resource": "*"}]
    iam_ok = [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::b/*"}]
    custom("iam-policy-allows-all-actions", "high", "IAM policy allows every action",
           "A policy that allows every action grants full control of the account.", "Grant only the actions the principal needs.",
           stmt_rule("", "", "IAM policy allows every action", "", "", iam_types, "PolicyDocument",
                     '\tst.Action in {"*", ["*"]}\n'),
           template(iam_types[0], {"PolicyName": "p", "PolicyDocument": {"Statement": iam_bad}}),
           template(iam_types[0], {"PolicyName": "p", "PolicyDocument": {"Statement": iam_ok}}))
    custom("iam-policy-allows-all-resources", "medium", "IAM policy allows actions on every resource",
           "A statement with Resource * applies its actions to all resources of the account.", "List the resource ARNs the actions need.",
           stmt_rule("", "", "IAM policy allows actions on every resource", "", "", iam_types, "PolicyDocument",
                     '\tst.Resource in {"*", ["*"]}\n\tnot st.Action in {"logs:CreateLogStream", "logs:PutLogEvents"}\n'),
           template(iam_types[0], {"PolicyName": "p", "PolicyDocument": {"Statement": [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "*"}]}}),
           template(iam_types[0], {"PolicyName": "p", "PolicyDocument": {"Statement": iam_ok}}))
    custom("iam-role-trust-wildcard-principal", "high", "IAM role trust policy allows a wildcard principal",
           "A trust policy with Principal * lets any account assume the role.", "Name the accounts or services that may assume the role.",
           stmt_rule("", "", "IAM role trust policy allows a wildcard principal", "", "", ["AWS::IAM::Role"], "AssumeRolePolicyDocument",
                     '\tst.Principal in {"*", {"AWS": "*"}}\n'),
           template("AWS::IAM::Role", {"AssumeRolePolicyDocument": {"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "sts:AssumeRole"}]}}),
           template("AWS::IAM::Role", {"AssumeRolePolicyDocument": {"Statement": [{"Effect": "Allow", "Principal": {"Service": "lambda.amazonaws.com"}, "Action": "sts:AssumeRole"}]}}))
    # ---- network ----
    emit("sg-ingress-open-ipv4", "high", EC2SG, "Security group allows ingress from any IPv4 address",
         "Open ingress exposes the attached resources to the whole internet.", "Restrict CidrIp to known ranges.",
         Eq("SecurityGroupIngress[].CidrIp", "0.0.0.0/0", "10.0.0.0/8"))
    emit("sg-ingress-open-ipv6", "high", EC2SG, "Security group allows ingress from any IPv6 address",
         "Open ingress exposes the attached resources to the whole internet.", "Restrict CidrIpv6 to known ranges.",
         Eq("SecurityGroupIngress[].CidrIpv6", "::/0", "fd00::/8"))
    emit("sg-egress-open", "medium", EC2SG, "Security group allows egress to any address",
         "Unrestricted egress makes data exfiltration easier.", "Restrict egress CidrIp to the destinations the workload needs.",
         Eq("SecurityGroupEgress[].CidrIp", "0.0.0.0/0", "10.0.0.0/8"))
    emit("sg-ingress-rule-open-ipv4", "high", "AWS::EC2::SecurityGroupIngress", "Security group ingress rule allows any IPv4 address",
         "Open ingress exposes the attached resources to the whole internet.", "Restrict CidrIp to known ranges.",
         Eq("CidrIp", "0.0.0.0/0", "10.0.0.0/8"))
    emit("sg-ingress-rule-open-ipv6", "high", "AWS::EC2::SecurityGroupIngress", "Security group ingress rule allows any IPv6 address",
         "Open ingress exposes the attached resources to the whole internet.", "Restrict CidrIpv6 to known ranges.",
         Eq("CidrIpv6", "::/0", "fd00::/8"))
    emit("sg-egress-rule-open", "medium", "AWS::EC2::SecurityGroupEgress", "Security group egress rule allows any address",
         "Unrestricted egress makes data exfiltration easier.", "Restrict CidrIp to the needed destinations.",
         Eq("CidrIp", "0.0.0.0/0", "10.0.0.0/8"))
    for port, name, slug in [(22, "SSH", "ssh"), (3389, "RDP", "rdp")]:
        inl = (f'deny contains res if {{\n\tinput.type == "AWS::EC2::SecurityGroup"\n\tsome r in input.attributes.SecurityGroupIngress\n'
               f'\tr.CidrIp == "0.0.0.0/0"\n\tis_number(r.FromPort)\n\tis_number(r.ToPort)\n\tr.FromPort <= {port}\n\t{port} <= r.ToPort\n'
               f'\tres := {{"msg": sprintf("%s: {name} is open to the internet", [input.address])}}\n}}\n\n'
               f'deny contains res if {{\n\tinput.type == "AWS::EC2::SecurityGroupIngress"\n\tinput.attributes.CidrIp == "0.0.0.0/0"\n'
               f'\tis_number(input.attributes.FromPort)\n\tis_number(input.attributes.ToPort)\n\tinput.attributes.FromPort <= {port}\n'
               f'\t{port} <= input.attributes.ToPort\n\tres := {{"msg": sprintf("%s: {name} is open to the internet", [input.address])}}\n}}\n')
        custom(f"sg-{slug}-open-to-internet", "high", f"{name} port is open to the internet",
               f"Exposing {name} to every address invites brute force and exploitation.", f"Limit port {port} to a bastion or VPN range.",
               inl,
               template(EC2SG, {"GroupDescription": "d", "SecurityGroupIngress": [{"IpProtocol": "tcp", "FromPort": port, "ToPort": port, "CidrIp": "0.0.0.0/0"}]}),
               template(EC2SG, {"GroupDescription": "d", "SecurityGroupIngress": [{"IpProtocol": "tcp", "FromPort": port, "ToPort": port, "CidrIp": "10.0.0.0/8"}]}))
    emit("nacl-entry-allows-any-ingress", "medium", "AWS::EC2::NetworkAclEntry", "Network ACL entry allows ingress from any address",
         "An allow entry for 0.0.0.0/0 removes the subnet-level filter.", "Restrict CidrBlock to known ranges.",
         Eq("CidrBlock", "0.0.0.0/0", "10.0.0.0/8"), when=[("RuleAction", ["allow"]), ("Egress", [False])])
    emit("subnet-public-ip-on-launch", "medium", "AWS::EC2::Subnet", "Subnet assigns public IP addresses on launch",
         "Instances launched here are reachable from the internet by default.", "Set MapPublicIpOnLaunch to false.",
         Eq("MapPublicIpOnLaunch", True, False))
    # ---- compute and storage ----
    emit("ebs-volume-unencrypted", "high", "AWS::EC2::Volume", "EBS volume is not encrypted",
         "Unencrypted volumes expose data from snapshots and detached disks.", "Set Encrypted to true.", NotTrue("Encrypted"))
    emit("ebs-volume-no-cmk", "low", "AWS::EC2::Volume", "EBS volume does not use a customer managed key",
         "The default key gives no key policy control or audit trail.", "Set KmsKeyId to a customer managed key.",
         Absent("KmsKeyId", "arn:aws:kms:us-east-1:123456789012:key/k"))
    emit("ec2-imds-v1-allowed", "medium", "AWS::EC2::Instance", "EC2 instance allows IMDSv1",
         "IMDSv1 requests can be forged through server-side request forgery.", "Set MetadataOptions.HttpTokens to required.",
         NotIn("MetadataOptions.HttpTokens", ["required"], "optional", absent_fails=True, ok="required"))
    emit("ec2-root-device-unencrypted", "high", "AWS::EC2::Instance", "EC2 instance block device is not encrypted",
         "Unencrypted block devices expose data on snapshots.", "Set Ebs.Encrypted to true on each block device mapping.",
         Falsy("BlockDeviceMappings[].Ebs.Encrypted"))
    emit("launch-template-imds-v1-allowed", "medium", "AWS::EC2::LaunchTemplate", "Launch template allows IMDSv1",
         "IMDSv1 requests can be forged through server-side request forgery.", "Set MetadataOptions.HttpTokens to required.",
         NotIn("LaunchTemplateData.MetadataOptions.HttpTokens", ["required"], "optional", absent_fails=True, ok="required"))
    emit("launch-template-device-unencrypted", "high", "AWS::EC2::LaunchTemplate", "Launch template block device is not encrypted",
         "Unencrypted block devices expose data on snapshots.", "Set Ebs.Encrypted to true.",
         Falsy("LaunchTemplateData.BlockDeviceMappings[].Ebs.Encrypted"))
    emit("efs-unencrypted", "high", "AWS::EFS::FileSystem", "EFS file system is not encrypted",
         "Unencrypted file systems expose data at rest.", "Set Encrypted to true.", NotTrue("Encrypted"))
    # ---- databases ----
    DB = "AWS::RDS::DBInstance"
    emit("rds-instance-unencrypted", "high", DB, "RDS instance storage is not encrypted",
         "Unencrypted storage exposes data in snapshots and backups.", "Set StorageEncrypted to true.", NotTrue("StorageEncrypted"))
    emit("rds-instance-public", "critical", DB, "RDS instance is publicly accessible",
         "A public database endpoint is reachable from the internet.", "Set PubliclyAccessible to false.", Eq("PubliclyAccessible", True, False))
    emit("rds-instance-short-backups", "medium", DB, "RDS instance keeps backups for fewer than 7 days",
         "Short retention limits point-in-time recovery.", "Set BackupRetentionPeriod to 7 or more.", Lt("BackupRetentionPeriod", 7, 1, 7))
    emit("rds-instance-no-deletion-protection", "low", DB, "RDS instance has no deletion protection",
         "The database can be deleted by one API call.", "Set DeletionProtection to true.", NotTrue("DeletionProtection"))
    emit("rds-instance-single-az", "low", DB, "RDS instance is not Multi-AZ",
         "A single zone outage takes the database down.", "Set MultiAZ to true.", NotTrue("MultiAZ"))
    emit("rds-instance-no-iam-auth", "low", DB, "RDS instance does not use IAM database authentication",
         "Password-only authentication is harder to rotate and audit.", "Set EnableIAMDatabaseAuthentication to true.",
         NotTrue("EnableIAMDatabaseAuthentication"))
    emit("rds-instance-minor-upgrades-off", "low", DB, "RDS instance disables automatic minor version upgrades",
         "Security patches are not applied automatically.", "Set AutoMinorVersionUpgrade to true.", Eq("AutoMinorVersionUpgrade", False, True))
    CL = "AWS::RDS::DBCluster"
    emit("rds-cluster-unencrypted", "high", CL, "RDS cluster storage is not encrypted",
         "Unencrypted storage exposes data in snapshots and backups.", "Set StorageEncrypted to true.", NotTrue("StorageEncrypted"))
    emit("rds-cluster-short-backups", "medium", CL, "RDS cluster keeps backups for fewer than 7 days",
         "Short retention limits point-in-time recovery.", "Set BackupRetentionPeriod to 7 or more.", Lt("BackupRetentionPeriod", 7, 1, 7))
    emit("rds-cluster-no-deletion-protection", "low", CL, "RDS cluster has no deletion protection",
         "The cluster can be deleted by one API call.", "Set DeletionProtection to true.", NotTrue("DeletionProtection"))
    emit("rds-cluster-no-iam-auth", "low", CL, "RDS cluster does not use IAM database authentication",
         "Password-only authentication is harder to rotate and audit.", "Set EnableIAMDatabaseAuthentication to true.",
         NotTrue("EnableIAMDatabaseAuthentication"))
    emit("docdb-unencrypted", "high", "AWS::DocDB::DBCluster", "DocumentDB cluster is not encrypted",
         "Unencrypted storage exposes data in snapshots and backups.", "Set StorageEncrypted to true.", NotTrue("StorageEncrypted"))
    emit("neptune-unencrypted", "high", "AWS::Neptune::DBCluster", "Neptune cluster is not encrypted",
         "Unencrypted storage exposes data in snapshots and backups.", "Set StorageEncrypted to true.", NotTrue("StorageEncrypted"))
    emit("redshift-unencrypted", "high", "AWS::Redshift::Cluster", "Redshift cluster is not encrypted",
         "Unencrypted storage exposes warehouse data.", "Set Encrypted to true.", NotTrue("Encrypted"))
    emit("redshift-public", "critical", "AWS::Redshift::Cluster", "Redshift cluster is publicly accessible",
         "A public endpoint is reachable from the internet.", "Set PubliclyAccessible to false.", Eq("PubliclyAccessible", True, False))
    emit("redshift-no-audit-logging", "low", "AWS::Redshift::Cluster", "Redshift cluster has no audit logging",
         "Connection and query activity is not recorded.", "Add LoggingProperties with a bucket name.",
         Absent("LoggingProperties", {"BucketName": "logs"}))
    emit("dynamodb-no-pitr", "low", "AWS::DynamoDB::Table", "DynamoDB table has no point-in-time recovery",
         "Accidental writes and deletes cannot be rolled back.", "Enable PointInTimeRecoverySpecification.",
         NotTrue("PointInTimeRecoverySpecification.PointInTimeRecoveryEnabled"))
    emit("dynamodb-no-cmk", "low", "AWS::DynamoDB::Table", "DynamoDB table does not use server-side encryption with KMS",
         "The default AWS owned key gives no key policy control.", "Set SSESpecification.SSEEnabled to true with a KMS key.",
         NotTrue("SSESpecification.SSEEnabled"))
    emit("elasticache-no-at-rest-encryption", "high", "AWS::ElastiCache::ReplicationGroup", "ElastiCache replication group is not encrypted at rest",
         "Unencrypted cache data is exposed on disk and in backups.", "Set AtRestEncryptionEnabled to true.", NotTrue("AtRestEncryptionEnabled"))
    emit("elasticache-no-transit-encryption", "high", "AWS::ElastiCache::ReplicationGroup", "ElastiCache replication group has no in-transit encryption",
         "Traffic to the cache can be read on the network.", "Set TransitEncryptionEnabled to true.", NotTrue("TransitEncryptionEnabled"))
    # ---- messaging ----
    custom("sqs-queue-unencrypted", "medium", "SQS queue is not encrypted",
           "Messages are stored without server-side encryption.", "Set SqsManagedSseEnabled or KmsMasterKeyId.",
           'deny contains res if {\n\tinput.type == "AWS::SQS::Queue"\n\tnot input.unknown_keys["KmsMasterKeyId"]\n\tnot input.unknown_keys["SqsManagedSseEnabled"]\n'
           '\tnot input.attributes.KmsMasterKeyId\n\tinput.attributes.SqsManagedSseEnabled != true\n'
           '\tres := {"msg": sprintf("%s: SQS queue is not encrypted", [input.address])}\n}\n',
           template("AWS::SQS::Queue", {"QueueName": "q", "SqsManagedSseEnabled": False}),
           template("AWS::SQS::Queue", {"QueueName": "q", "KmsMasterKeyId": "alias/queue"}))
    emit("sns-topic-unencrypted", "medium", "AWS::SNS::Topic", "SNS topic is not encrypted with KMS",
         "Messages are stored without a customer managed key.", "Set KmsMasterKeyId.", Absent("KmsMasterKeyId", "alias/topic"))
    emit("kinesis-stream-unencrypted", "medium", "AWS::Kinesis::Stream", "Kinesis stream is not encrypted",
         "Records are stored without server-side encryption.", "Add StreamEncryption with EncryptionType KMS.",
         Absent("StreamEncryption", {"EncryptionType": "KMS", "KeyId": "alias/stream"}))
    emit("msk-plaintext-client-traffic", "high", "AWS::MSK::Cluster", "MSK cluster allows plaintext client traffic",
         "Clients can send data to brokers without TLS.", "Set EncryptionInfo.EncryptionInTransit.ClientBroker to TLS.",
         NotIn("EncryptionInfo.EncryptionInTransit.ClientBroker", ["TLS"], "TLS_PLAINTEXT", ok="TLS"))
    # ---- logging and keys ----
    CT = "AWS::CloudTrail::Trail"
    emit("cloudtrail-not-logging", "high", CT, "CloudTrail trail is not logging",
         "A stopped trail records no API activity.", "Set IsLogging to true.", NotTrue("IsLogging"))
    emit("cloudtrail-no-log-validation", "medium", CT, "CloudTrail log file validation is off",
         "Tampering with delivered logs cannot be detected.", "Set EnableLogFileValidation to true.", NotTrue("EnableLogFileValidation"))
    emit("cloudtrail-single-region", "medium", CT, "CloudTrail trail does not cover all regions",
         "Activity in other regions is not recorded.", "Set IsMultiRegionTrail to true.", NotTrue("IsMultiRegionTrail"))
    emit("cloudtrail-no-kms", "medium", CT, "CloudTrail logs are not encrypted with a KMS key",
         "Log files are encrypted with S3-managed keys only.", "Set KMSKeyId.", Absent("KMSKeyId", "alias/trail"))
    emit("kms-key-rotation-off", "medium", "AWS::KMS::Key", "KMS key rotation is not enabled",
         "A long-lived key increases exposure after a compromise.", "Set EnableKeyRotation to true.", NotTrue("EnableKeyRotation"))
    emit("log-group-no-kms", "low", "AWS::Logs::LogGroup", "CloudWatch log group is not encrypted with KMS",
         "Log data is stored without a customer managed key.", "Set KmsKeyId.", Absent("KmsKeyId", "arn:aws:kms:us-east-1:123456789012:key/k"))
    emit("log-group-no-retention", "low", "AWS::Logs::LogGroup", "CloudWatch log group has no retention period",
         "Logs are kept forever, which raises cost and exposure.", "Set RetentionInDays.", Absent("RetentionInDays", 365))
    emit("secret-no-kms", "low", "AWS::SecretsManager::Secret", "Secrets Manager secret does not use a customer managed key",
         "The default key gives no key policy control.", "Set KmsKeyId.", Absent("KmsKeyId", "alias/secret"))
    # ---- edge and API ----
    LB = "AWS::ElasticLoadBalancingV2::Listener"
    custom("elbv2-listener-plain-http", "medium", "Load balancer listener uses plain HTTP",
           "Traffic is sent without encryption.", "Use HTTPS, or redirect HTTP to HTTPS.",
           'deny contains res if {\n\tinput.type == "AWS::ElasticLoadBalancingV2::Listener"\n\tinput.attributes.Protocol == "HTTP"\n'
           '\tnot redirects\n\tres := {"msg": sprintf("%s: listener uses plain HTTP", [input.address])}\n}\n\n'
           'redirects if {\n\tsome a in input.attributes.DefaultActions\n\ta.Type == "redirect"\n}\n',
           template(LB, {"Port": 80, "Protocol": "HTTP", "DefaultActions": [{"Type": "forward", "TargetGroupArn": "arn:aws:elasticloadbalancing:us-east-1:123456789012:targetgroup/t/1"}]}),
           template(LB, {"Port": 80, "Protocol": "HTTP", "DefaultActions": [{"Type": "redirect", "RedirectConfig": {"Protocol": "HTTPS", "Port": "443", "StatusCode": "HTTP_301"}}]}))
    emit("elbv2-listener-old-tls-policy", "high", LB, "Load balancer listener uses an outdated TLS policy",
         "Old policies allow TLS 1.0 and 1.1.", "Use a TLS 1.2 or TLS 1.3 policy.",
         Eq("SslPolicy", ["ELBSecurityPolicy-2016-08", "ELBSecurityPolicy-TLS-1-0-2015-04", "ELBSecurityPolicy-TLS-1-1-2017-01"],
            "ELBSecurityPolicy-TLS13-1-2-2021-06"))
    CF = "AWS::CloudFront::Distribution"
    emit("cloudfront-old-tls", "high", CF, "CloudFront distribution allows old TLS versions",
         "TLS 1.0 and 1.1 are deprecated.", "Set MinimumProtocolVersion to TLSv1.2_2021 or newer.",
         Eq("DistributionConfig.ViewerCertificate.MinimumProtocolVersion", ["TLSv1", "TLSv1_2016", "TLSv1.1_2016"], "TLSv1.2_2021"))
    emit("cloudfront-allows-http", "medium", CF, "CloudFront distribution serves viewers over plain HTTP",
         "Viewers can fetch content without encryption.", "Set ViewerProtocolPolicy to redirect-to-https or https-only.",
         Eq("DistributionConfig.DefaultCacheBehavior.ViewerProtocolPolicy", "allow-all", "redirect-to-https"))
    emit("cloudfront-no-logging", "low", CF, "CloudFront distribution has no access logging",
         "Requests cannot be audited.", "Add a Logging block.", Absent("DistributionConfig.Logging", {"Bucket": "logs.s3.amazonaws.com"}))
    emit("cloudfront-no-waf", "low", CF, "CloudFront distribution has no web ACL",
         "Requests are not filtered by a WAF.", "Set WebACLId.", Absent("DistributionConfig.WebACLId", "arn:aws:wafv2:us-east-1:123456789012:global/webacl/w/1"))
    ES = ["AWS::OpenSearchService::Domain", "AWS::Elasticsearch::Domain"]
    emit("search-domain-no-rest-encryption", "high", ES, "Search domain is not encrypted at rest",
         "Index data is stored unencrypted.", "Set EncryptionAtRestOptions.Enabled to true.", NotTrue("EncryptionAtRestOptions.Enabled"))
    emit("search-domain-no-node-encryption", "high", ES, "Search domain has no node-to-node encryption",
         "Cluster traffic can be read on the network.", "Set NodeToNodeEncryptionOptions.Enabled to true.", NotTrue("NodeToNodeEncryptionOptions.Enabled"))
    emit("search-domain-http-allowed", "high", ES, "Search domain does not enforce HTTPS",
         "Clients can connect without TLS.", "Set DomainEndpointOptions.EnforceHTTPS to true.", NotTrue("DomainEndpointOptions.EnforceHTTPS"))
    emit("lambda-no-tracing", "info", "AWS::Lambda::Function", "Lambda function has no active tracing",
         "Without tracing, request paths are hard to investigate.", "Set TracingConfig.Mode to Active.",
         NotIn("TracingConfig.Mode", ["Active"], "PassThrough", absent_fails=True, ok="Active"))
    emit("lambda-permission-any-principal", "high", "AWS::Lambda::Permission", "Lambda permission allows any principal",
         "Any account or caller can invoke the function.", "Name the service or account that may invoke it.",
         Eq("Principal", "*", "events.amazonaws.com"))
    emit("apigw-method-no-auth", "high", "AWS::ApiGateway::Method", "API Gateway method has no authorization",
         "Anyone can call the method.", "Set AuthorizationType to IAM, COGNITO_USER_POOLS or CUSTOM.",
         Eq("AuthorizationType", "NONE", "AWS_IAM"), when=[("HttpMethod", ["GET", "POST", "PUT", "DELETE", "PATCH", "ANY"])])
    emit("apigw-stage-no-access-logs", "low", "AWS::ApiGateway::Stage", "API Gateway stage has no access logging",
         "Requests cannot be audited.", "Add AccessLogSetting with a destination.",
         Absent("AccessLogSetting", {"DestinationArn": "arn:aws:logs:us-east-1:123456789012:log-group:g"}))
    emit("apigw-stage-no-tracing", "info", "AWS::ApiGateway::Stage", "API Gateway stage has no X-Ray tracing",
         "Without tracing, request paths are hard to investigate.", "Set TracingEnabled to true.", NotTrue("TracingEnabled"))
    # ---- containers and ML ----
    emit("ecr-no-scan-on-push", "medium", "AWS::ECR::Repository", "ECR repository does not scan images on push",
         "Known vulnerabilities in pushed images are not reported.", "Set ImageScanningConfiguration.ScanOnPush to true.",
         NotTrue("ImageScanningConfiguration.ScanOnPush"))
    emit("ecr-mutable-tags", "medium", "AWS::ECR::Repository", "ECR repository allows mutable tags",
         "A tag can be moved to different content.", "Set ImageTagMutability to IMMUTABLE.",
         NotIn("ImageTagMutability", ["IMMUTABLE"], "MUTABLE", ok="IMMUTABLE"))
    emit("ecs-privileged-container", "critical", "AWS::ECS::TaskDefinition", "ECS container runs in privileged mode",
         "A privileged container has host-level access.", "Set Privileged to false.", Eq("ContainerDefinitions[].Privileged", True, False))
    emit("eks-public-endpoint", "high", "AWS::EKS::Cluster", "EKS API endpoint is public",
         "The control plane is reachable from the internet.", "Set ResourcesVpcConfig.EndpointPublicAccess to false or restrict PublicAccessCidrs.",
         Eq("ResourcesVpcConfig.EndpointPublicAccess", True, False))
    emit("eks-no-secrets-encryption", "medium", "AWS::EKS::Cluster", "EKS cluster does not encrypt Kubernetes secrets",
         "Secrets are stored in etcd without envelope encryption.", "Add EncryptionConfig with a KMS key.",
         Absent("EncryptionConfig", [{"Resources": ["secrets"], "Provider": {"KeyArn": "arn:aws:kms:us-east-1:123456789012:key/k"}}]))
    emit("sagemaker-notebook-direct-internet", "medium", "AWS::SageMaker::NotebookInstance", "SageMaker notebook has direct internet access",
         "Internet access bypasses VPC controls.", "Set DirectInternetAccess to Disabled.", Eq("DirectInternetAccess", "Enabled", "Disabled"))
    emit("sagemaker-notebook-root-access", "medium", "AWS::SageMaker::NotebookInstance", "SageMaker notebook grants root access",
         "Users can change the notebook host.", "Set RootAccess to Disabled.", Eq("RootAccess", "Enabled", "Disabled"))
    emit("sagemaker-notebook-no-kms", "low", "AWS::SageMaker::NotebookInstance", "SageMaker notebook volume is not encrypted with KMS",
         "The attached volume uses the default key.", "Set KmsKeyId.", Absent("KmsKeyId", "alias/nb"))
    emit("athena-results-unencrypted", "medium", "AWS::Athena::WorkGroup", "Athena workgroup does not encrypt query results",
         "Result files are stored unencrypted.", "Set EncryptionConfiguration under ResultConfiguration.",
         Absent("WorkGroupConfiguration.ResultConfiguration.EncryptionConfiguration", {"EncryptionOption": "SSE_KMS"}))
