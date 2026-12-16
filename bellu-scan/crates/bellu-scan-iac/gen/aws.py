"""AWS Terraform rules, written from AWS service documentation and the
CIS AWS Foundations Benchmark topics. Original text and fixtures."""
from lib import Block
from tf import *

CL = "aws"


def e(*a, **k):
    emit(CL, *a, **k)


def pol_star(slug, rtype, attr, title):
    """IAM-style policy documents that allow every action."""
    bad = '$raw:<<EOT\n{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}\nEOT'
    good = '$raw:<<EOT\n{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}\nEOT'
    e(slug, "high", rtype, title, "A policy that allows every action grants full control of the account.",
      "Grant only the actions the principal needs.",
      Re(attr, r'"Effect"\s*:\s*"Allow"[^}]*"Action"\s*:\s*"\*"', bad, good))


def wildcard_principal(slug, rtype, attr, title):
    bad = '$raw:<<EOT\n{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}\nEOT'
    good = '$raw:<<EOT\n{"Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"s3:GetObject","Resource":"*"}]}\nEOT'
    e(slug, "high", rtype, title, "A wildcard principal lets any AWS account, or anyone, use the resource.",
      "Name the accounts or roles that need access.",
      Re(attr, r'"Principal"\s*:\s*(\{\s*"AWS"\s*:\s*)?"\*"', bad, good))


def run():
    # ---- S3 ----
    e("s3-public-acl", "high", "aws_s3_bucket", "S3 bucket has a public ACL",
      "A public ACL exposes bucket objects to the internet.", "Use the private ACL and grant access through policies.",
      Eq("acl", ["public-read", "public-read-write", "authenticated-read"], "private"))
    e("s3-acl-resource-public", "high", "aws_s3_bucket_acl", "S3 bucket ACL resource grants public access",
      "A public canned ACL exposes bucket objects.", "Set the ACL to private.",
      Eq("acl", ["public-read", "public-read-write", "authenticated-read"], "private"))
    e("s3-versioning-disabled", "low", "aws_s3_bucket", "S3 bucket versioning is not enabled",
      "Without versioning, overwritten or deleted objects cannot be recovered.", "Add a versioning block with enabled = true.",
      NotTrue("versioning[].enabled"))
    e("s3-versioning-suspended", "low", "aws_s3_bucket_versioning", "S3 bucket versioning is suspended or disabled",
      "Suspended versioning stops protecting new object versions.", "Set the versioning status to Enabled.",
      NotIn("versioning_configuration[].status", ["Enabled"], "Suspended"))
    e("s3-no-access-logging", "low", "aws_s3_bucket", "S3 bucket has no access logging",
      "Without access logs, requests to the bucket cannot be audited.", "Add a logging block that names a target bucket.",
      Absent("logging[]", {"target_bucket": "logs"}))
    e("s3-no-default-encryption", "high", "aws_s3_bucket", "S3 bucket has no default encryption",
      "Objects written without an encryption header are stored unencrypted.", "Add a server_side_encryption_configuration block.",
      Absent("server_side_encryption_configuration[]", {"rule": Block({"apply_server_side_encryption_by_default": Block({"sse_algorithm": "aws:kms"})})}))
    e("s3-sse-not-kms", "low", "aws_s3_bucket_server_side_encryption_configuration", "S3 bucket encryption does not use a KMS key",
      "SSE-S3 keys give no per-key access control or audit trail.", "Use sse_algorithm aws:kms with a customer managed key.",
      NotIn("rule[].apply_server_side_encryption_by_default[].sse_algorithm", ["aws:kms", "aws:kms:dsse"], "AES256"))
    for attr, slug, nm in [("block_public_acls", "s3-block-public-acls-off", "block_public_acls"),
                           ("block_public_policy", "s3-block-public-policy-off", "block_public_policy"),
                           ("ignore_public_acls", "s3-ignore-public-acls-off", "ignore_public_acls"),
                           ("restrict_public_buckets", "s3-restrict-public-buckets-off", "restrict_public_buckets")]:
        e(slug, "high", "aws_s3_bucket_public_access_block", f"S3 public access block does not set {nm}",
          "Without this setting public ACLs or policies can expose the bucket.", f"Set {nm} = true.",
          NotTrue(attr))
    wildcard_principal("s3-policy-wildcard-principal", "aws_s3_bucket_policy", "policy", "S3 bucket policy allows a wildcard principal")
    # ---- network ----
    e("sg-ingress-open-ipv4", "high", "aws_security_group", "Security group allows ingress from any IPv4 address",
      "Open ingress exposes the attached resources to the whole internet.", "Restrict cidr_blocks to known ranges.",
      Eq("ingress[].cidr_blocks[*]", "0.0.0.0/0", ["10.0.0.0/8"]))
    e("sg-ingress-open-ipv6", "high", "aws_security_group", "Security group allows ingress from any IPv6 address",
      "Open ingress exposes the attached resources to the whole internet.", "Restrict ipv6_cidr_blocks to known ranges.",
      Eq("ingress[].ipv6_cidr_blocks[*]", "::/0", ["fd00::/8"]))
    e("sg-egress-open", "medium", "aws_security_group", "Security group allows egress to any address",
      "Unrestricted egress makes data exfiltration easier.", "Restrict egress to the destinations the workload needs.",
      Eq("egress[].cidr_blocks[*]", "0.0.0.0/0", ["10.0.0.0/8"]))
    e("sg-no-description", "low", "aws_security_group", "Security group has no description",
      "A description records why the group exists.", "Set description.", Absent("description", "web tier"))
    e("sg-rule-ingress-open", "high", "aws_security_group_rule", "Security group rule allows ingress from any address",
      "Open ingress exposes the attached resources to the whole internet.", "Restrict cidr_blocks to known ranges.",
      Eq("cidr_blocks[*]", "0.0.0.0/0", ["10.0.0.0/8"]), when=[("type", ["ingress"])])
    e("sg-rule-egress-open", "medium", "aws_security_group_rule", "Security group rule allows egress to any address",
      "Unrestricted egress makes data exfiltration easier.", "Restrict cidr_blocks to the needed destinations.",
      Eq("cidr_blocks[*]", "0.0.0.0/0", ["10.0.0.0/8"]), when=[("type", ["egress"])])
    e("vpc-sg-ingress-rule-open-ipv4", "high", "aws_vpc_security_group_ingress_rule", "VPC ingress rule allows any IPv4 address",
      "Open ingress exposes the attached resources to the whole internet.", "Restrict cidr_ipv4.",
      Eq("cidr_ipv4", "0.0.0.0/0", "10.0.0.0/8"))
    e("vpc-sg-ingress-rule-open-ipv6", "high", "aws_vpc_security_group_ingress_rule", "VPC ingress rule allows any IPv6 address",
      "Open ingress exposes the attached resources to the whole internet.", "Restrict cidr_ipv6.",
      Eq("cidr_ipv6", "::/0", "fd00::/8"))
    e("subnet-auto-public-ip", "medium", "aws_subnet", "Subnet assigns public IPs on launch",
      "Every instance in the subnet gets an internet-facing address.", "Set map_public_ip_on_launch = false.",
      IsTrue("map_public_ip_on_launch"))
    e("default-vpc-used", "low", "aws_default_vpc", "The default VPC is managed in code",
      "The default VPC has permissive defaults and is shared by every workload.", "Create dedicated VPCs.",
      Always("aws_vpc"))
    e("nacl-rule-open-ingress", "high", "aws_network_acl_rule", "Network ACL rule allows ingress from any address",
      "Open ACL rules expose subnets to the internet.", "Restrict cidr_block.",
      Eq("cidr_block", "0.0.0.0/0", "10.0.0.0/8"), when=[("egress", [False]), ("rule_action", ["allow"])])
    e("flow-log-not-all", "low", "aws_flow_log", "VPC flow log does not capture all traffic",
      "Accepted-only or rejected-only logs hide part of the traffic.", "Set traffic_type = ALL.",
      NotIn("traffic_type", ["ALL"], "REJECT"))
    # ---- EC2 / EBS ----
    e("ebs-volume-unencrypted", "high", "aws_ebs_volume", "EBS volume is not encrypted", "Unencrypted volumes expose data at rest.",
      "Set encrypted = true.", NotTrue("encrypted"))
    e("ebs-volume-no-cmk", "low", "aws_ebs_volume", "EBS volume does not use a customer managed key",
      "A customer managed key gives control over key access and rotation.", "Set kms_key_id.", Absent("kms_key_id", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    e("ec2-imdsv1-allowed", "high", "aws_instance", "EC2 instance allows IMDSv1",
      "IMDSv1 is exposed to server-side request forgery.", "Set metadata_options.http_tokens = required.",
      NotIn("metadata_options[].http_tokens", ["required"], "optional", absent_fails=True))
    e("ec2-root-volume-unencrypted", "high", "aws_instance", "EC2 root volume is not encrypted",
      "Unencrypted root volumes expose data at rest.", "Set root_block_device.encrypted = true.",
      NotTrue("root_block_device[].encrypted"))
    e("ec2-ebs-device-unencrypted", "high", "aws_instance", "EC2 extra EBS volume is not encrypted",
      "Unencrypted volumes expose data at rest.", "Set encrypted = true on each ebs_block_device.",
      Falsy("ebs_block_device[].encrypted"))
    e("ec2-public-ip", "medium", "aws_instance", "EC2 instance gets a public IP",
      "A public address makes the instance reachable from the internet.", "Set associate_public_ip_address = false.",
      IsTrue("associate_public_ip_address"))
    e("ec2-user-data-secret", "high", "aws_instance", "EC2 user data contains an AWS secret key",
      "User data is readable from the instance metadata and the console.", "Use an instance profile or Secrets Manager.",
      Re("user_data", r"AWS_SECRET_ACCESS_KEY\s*=", "export AWS_SECRET_ACCESS_KEY=abcd", "echo hello"))
    e("ec2-no-detailed-monitoring", "low", "aws_instance", "EC2 detailed monitoring is off",
      "Basic monitoring has five-minute granularity.", "Set monitoring = true.", NotTrue("monitoring"))
    e("launch-template-imdsv1-allowed", "high", "aws_launch_template", "Launch template allows IMDSv1",
      "IMDSv1 is exposed to server-side request forgery.", "Set metadata_options.http_tokens = required.",
      NotIn("metadata_options[].http_tokens", ["required"], "optional", absent_fails=True))
    e("launch-template-volume-unencrypted", "high", "aws_launch_template", "Launch template volume is not encrypted",
      "Unencrypted volumes expose data at rest.", "Set ebs.encrypted = true.",
      Falsy("block_device_mappings[].ebs[].encrypted"))
    e("launch-config-root-unencrypted", "high", "aws_launch_configuration", "Launch configuration root volume is not encrypted",
      "Unencrypted volumes expose data at rest.", "Set root_block_device.encrypted = true.",
      NotTrue("root_block_device[].encrypted"))
    e("launch-config-public-ip", "medium", "aws_launch_configuration", "Launch configuration assigns public IPs",
      "Instances become reachable from the internet.", "Set associate_public_ip_address = false.",
      IsTrue("associate_public_ip_address"))
    e("launch-config-user-data-secret", "high", "aws_launch_configuration", "Launch configuration user data contains an AWS secret key",
      "User data is readable from the instance metadata and the console.", "Use an instance profile.",
      Re("user_data", r"AWS_SECRET_ACCESS_KEY\s*=", "export AWS_SECRET_ACCESS_KEY=abcd", "echo hello"))
    # ---- RDS & data stores ----
    e("rds-instance-unencrypted", "high", "aws_db_instance", "RDS instance storage is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set storage_encrypted = true.", NotTrue("storage_encrypted"))
    e("rds-instance-public", "high", "aws_db_instance", "RDS instance is publicly accessible", "A public database can be reached from the internet.",
      "Set publicly_accessible = false.", IsTrue("publicly_accessible"))
    e("rds-instance-short-backup", "medium", "aws_db_instance", "RDS backup retention is shorter than seven days",
      "Short retention limits point-in-time recovery.", "Set backup_retention_period to 7 or more.", Lt("backup_retention_period", 7, 0))
    e("rds-instance-no-deletion-protection", "medium", "aws_db_instance", "RDS instance has no deletion protection",
      "The database can be deleted by one API call.", "Set deletion_protection = true.", NotTrue("deletion_protection"))
    e("rds-instance-no-iam-auth", "low", "aws_db_instance", "RDS instance does not use IAM authentication",
      "Password-only access is harder to audit and rotate.", "Set iam_database_authentication_enabled = true.",
      NotTrue("iam_database_authentication_enabled"))
    e("rds-instance-single-az", "low", "aws_db_instance", "RDS instance is not multi-AZ", "A zone outage takes the database down.",
      "Set multi_az = true.", NotTrue("multi_az"))
    e("rds-instance-no-minor-upgrades", "low", "aws_db_instance", "RDS automatic minor upgrades are off", "Security patches are not applied.",
      "Set auto_minor_version_upgrade = true.", Eq("auto_minor_version_upgrade", False, True))
    e("rds-instance-no-snapshot-tags", "low", "aws_db_instance", "RDS instance does not copy tags to snapshots",
      "Snapshots lose ownership and classification tags.", "Set copy_tags_to_snapshot = true.", NotTrue("copy_tags_to_snapshot"))
    e("rds-instance-skip-final-snapshot", "medium", "aws_db_instance", "RDS instance skips the final snapshot",
      "Deleting the instance destroys its data.", "Set skip_final_snapshot = false.", IsTrue("skip_final_snapshot"))
    e("rds-instance-no-log-exports", "low", "aws_db_instance", "RDS instance exports no logs", "Database logs are not available for audit.",
      "Set enabled_cloudwatch_logs_exports.", Absent("enabled_cloudwatch_logs_exports", ["audit"]))
    e("rds-cluster-unencrypted", "high", "aws_rds_cluster", "RDS cluster storage is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set storage_encrypted = true.", NotTrue("storage_encrypted"))
    e("rds-cluster-short-backup", "medium", "aws_rds_cluster", "RDS cluster backup retention is shorter than seven days",
      "Short retention limits point-in-time recovery.", "Set backup_retention_period to 7 or more.", Lt("backup_retention_period", 7, 1))
    e("rds-cluster-no-deletion-protection", "medium", "aws_rds_cluster", "RDS cluster has no deletion protection",
      "The cluster can be deleted by one API call.", "Set deletion_protection = true.", NotTrue("deletion_protection"))
    e("rds-cluster-no-iam-auth", "low", "aws_rds_cluster", "RDS cluster does not use IAM authentication",
      "Password-only access is harder to audit and rotate.", "Set iam_database_authentication_enabled = true.",
      NotTrue("iam_database_authentication_enabled"))
    e("rds-cluster-no-log-exports", "low", "aws_rds_cluster", "RDS cluster exports no logs", "Database logs are not available for audit.",
      "Set enabled_cloudwatch_logs_exports.", Absent("enabled_cloudwatch_logs_exports", ["audit"]))
    e("db-security-group-used", "low", "aws_db_security_group", "Legacy DB security group is used",
      "DB security groups belong to EC2-Classic and are retired.", "Use VPC security groups.", Always("aws_security_group"))
    e("redshift-unencrypted", "high", "aws_redshift_cluster", "Redshift cluster is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set encrypted = true.", NotTrue("encrypted"))
    e("redshift-public", "high", "aws_redshift_cluster", "Redshift cluster is publicly accessible", "A public warehouse can be reached from the internet.",
      "Set publicly_accessible = false.", IsTrue("publicly_accessible"))
    e("redshift-no-enhanced-vpc-routing", "low", "aws_redshift_cluster", "Redshift enhanced VPC routing is off",
      "COPY and UNLOAD traffic leaves the VPC.", "Set enhanced_vpc_routing = true.", NotTrue("enhanced_vpc_routing"))
    e("elasticache-no-transit-encryption", "high", "aws_elasticache_replication_group", "ElastiCache group has no in-transit encryption",
      "Cache traffic can be read on the network.", "Set transit_encryption_enabled = true.", NotTrue("transit_encryption_enabled"))
    e("elasticache-no-rest-encryption", "high", "aws_elasticache_replication_group", "ElastiCache group has no encryption at rest",
      "Unencrypted storage exposes data at rest.", "Set at_rest_encryption_enabled = true.", NotTrue("at_rest_encryption_enabled"))
    e("elasticache-no-auth-token", "medium", "aws_elasticache_replication_group", "ElastiCache group has no auth token",
      "Clients can connect without a password.", "Set auth_token.", Absent("auth_token", "${var.token}"))
    e("dynamodb-no-pitr", "medium", "aws_dynamodb_table", "DynamoDB table has no point-in-time recovery",
      "Accidental writes cannot be rolled back.", "Enable point_in_time_recovery.", NotTrue("point_in_time_recovery[].enabled"))
    e("dynamodb-sse-disabled", "medium", "aws_dynamodb_table", "DynamoDB server-side encryption is disabled",
      "The table does not use a customer managed key.", "Set server_side_encryption.enabled = true.",
      Eq("server_side_encryption[].enabled", False, True))
    e("docdb-unencrypted", "high", "aws_docdb_cluster", "DocumentDB cluster is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set storage_encrypted = true.", NotTrue("storage_encrypted"))
    e("docdb-no-log-exports", "low", "aws_docdb_cluster", "DocumentDB cluster exports no logs", "Audit logs are not available.",
      "Set enabled_cloudwatch_logs_exports.", Absent("enabled_cloudwatch_logs_exports", ["audit"]))
    e("neptune-unencrypted", "high", "aws_neptune_cluster", "Neptune cluster is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set storage_encrypted = true.", NotTrue("storage_encrypted"))
    e("neptune-no-log-exports", "low", "aws_neptune_cluster", "Neptune cluster exports no logs", "Audit logs are not available.",
      "Set enable_cloudwatch_logs_exports.", Absent("enable_cloudwatch_logs_exports", ["audit"]))
    e("efs-unencrypted", "high", "aws_efs_file_system", "EFS file system is not encrypted", "Unencrypted storage exposes data at rest.",
      "Set encrypted = true.", NotTrue("encrypted"))
    e("kinesis-stream-unencrypted", "medium", "aws_kinesis_stream", "Kinesis stream is not encrypted with KMS",
      "Records are stored without a key you control.", "Set encryption_type = KMS.",
      NotIn("encryption_type", ["KMS"], "NONE", absent_fails=True))
    e("msk-plaintext-client-traffic", "high", "aws_msk_cluster", "MSK cluster allows plaintext client traffic",
      "Messages can be read on the network.", "Set client_broker = TLS.",
      Eq("encryption_info[].encryption_in_transit[].client_broker", ["PLAINTEXT", "TLS_PLAINTEXT"], "TLS"))
    e("msk-no-cmk", "low", "aws_msk_cluster", "MSK cluster does not use a customer managed key",
      "Data at rest uses a service key.", "Set encryption_at_rest_kms_key_arn.",
      Absent("encryption_info[].encryption_at_rest_kms_key_arn", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    e("mq-broker-public", "high", "aws_mq_broker", "MQ broker is publicly accessible", "A public broker can be reached from the internet.",
      "Set publicly_accessible = false.", IsTrue("publicly_accessible"))
    e("mq-no-general-logs", "low", "aws_mq_broker", "MQ broker does not write general logs", "Broker activity cannot be audited.",
      "Set logs.general = true.", NotTrue("logs[].general"))
    e("dms-instance-public", "high", "aws_dms_replication_instance", "DMS replication instance is public", "A public instance can be reached from the internet.",
      "Set publicly_accessible = false.", IsTrue("publicly_accessible"))
    e("workspaces-root-unencrypted", "high", "aws_workspaces_workspace", "WorkSpace root volume is not encrypted",
      "Unencrypted volumes expose data at rest.", "Set root_volume_encryption_enabled = true.", NotTrue("root_volume_encryption_enabled"))
    e("workspaces-user-unencrypted", "high", "aws_workspaces_workspace", "WorkSpace user volume is not encrypted",
      "Unencrypted volumes expose data at rest.", "Set user_volume_encryption_enabled = true.", NotTrue("user_volume_encryption_enabled"))
    e("athena-workgroup-unencrypted", "medium", "aws_athena_workgroup", "Athena workgroup results are not encrypted",
      "Query results are written unencrypted.", "Add encryption_configuration to result_configuration.",
      Absent("configuration[].result_configuration[].encryption_configuration[]", {"encryption_option": "SSE_KMS"}))
    e("athena-workgroup-config-not-enforced", "low", "aws_athena_workgroup", "Athena workgroup settings can be overridden",
      "Clients can bypass the result location and encryption.", "Set enforce_workgroup_configuration = true.",
      NotTrue("configuration[].enforce_workgroup_configuration"))
    e("codebuild-artifact-unencrypted", "medium", "aws_codebuild_project", "CodeBuild artifacts are not encrypted",
      "Build outputs are stored unencrypted.", "Set artifacts.encryption_disabled = false.", IsTrue("artifacts[].encryption_disabled"))
    e("codebuild-no-cmk", "low", "aws_codebuild_project", "CodeBuild project has no customer managed key",
      "Artifacts use a service key.", "Set encryption_key.", Absent("encryption_key", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    # ---- keys, secrets, messaging ----
    e("kms-no-rotation", "medium", "aws_kms_key", "KMS key rotation is off", "Long-lived key material raises the impact of a leak.",
      "Set enable_key_rotation = true.", NotTrue("enable_key_rotation"))
    e("kms-short-deletion-window", "low", "aws_kms_key", "KMS key deletion window is short", "A short window leaves little time to undo a mistake.",
      "Set deletion_window_in_days to 14 or more.", Lt("deletion_window_in_days", 14, 7))
    e("secret-no-cmk", "low", "aws_secretsmanager_secret", "Secret does not use a customer managed key", "The secret uses the default service key.",
      "Set kms_key_id.", Absent("kms_key_id", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    e("ssm-parameter-not-secure", "low", "aws_ssm_parameter", "SSM parameter is stored as plain String", "Plain parameters are readable by anyone with read access.",
      "Use type SecureString for sensitive values.", Eq("type", ["String", "StringList"], "SecureString"))
    e("sns-topic-unencrypted", "medium", "aws_sns_topic", "SNS topic is not encrypted", "Messages are stored unencrypted.",
      "Set kms_master_key_id.", Absent("kms_master_key_id", "alias/aws/sns"))
    e("sns-subscription-http", "medium", "aws_sns_topic_subscription", "SNS subscription uses plain HTTP", "Messages travel unencrypted.",
      "Use the https protocol.", Eq("protocol", "http", "https"))
    wildcard_principal("sns-policy-wildcard-principal", "aws_sns_topic_policy", "policy", "SNS topic policy allows a wildcard principal")
    wildcard_principal("sqs-policy-wildcard-principal", "aws_sqs_queue_policy", "policy", "SQS queue policy allows a wildcard principal")
    emit_custom(CL, "sqs-queue-unencrypted", "medium", "SQS queue is not encrypted", "Messages are stored unencrypted.",
                "Set sqs_managed_sse_enabled = true or kms_master_key_id.",
                '''
deny contains res if {
	input.type == "aws_sqs_queue"
	not input.unknown_keys.kms_master_key_id
	not input.unknown_keys.sqs_managed_sse_enabled
	not input.attributes.kms_master_key_id
	not input.attributes.sqs_managed_sse_enabled == true
	res := {"msg": sprintf("%s: SQS queue is not encrypted", [input.address])}
}
''', 'resource "aws_sqs_queue" "main" {\n  name = "jobs"\n}\n',
                'resource "aws_sqs_queue" "main" {\n  name                    = "jobs"\n  sqs_managed_sse_enabled = true\n}\n')
    # ---- audit & monitoring ----
    e("cloudtrail-not-multi-region", "medium", "aws_cloudtrail", "CloudTrail does not cover all regions", "Activity in other regions goes unrecorded.",
      "Set is_multi_region_trail = true.", NotTrue("is_multi_region_trail"))
    e("cloudtrail-no-log-validation", "medium", "aws_cloudtrail", "CloudTrail log file validation is off", "Tampered logs cannot be detected.",
      "Set enable_log_file_validation = true.", NotTrue("enable_log_file_validation"))
    e("cloudtrail-no-cmk", "medium", "aws_cloudtrail", "CloudTrail logs do not use a customer managed key", "Logs use a service key.",
      "Set kms_key_id.", Absent("kms_key_id", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    e("cloudtrail-no-global-events", "low", "aws_cloudtrail", "CloudTrail skips global service events", "IAM activity is not recorded.",
      "Set include_global_service_events = true.", Eq("include_global_service_events", False, True))
    e("cloudwatch-log-group-no-cmk", "low", "aws_cloudwatch_log_group", "Log group does not use a customer managed key", "Logs use a service key.",
      "Set kms_key_id.", Absent("kms_key_id", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    e("cloudwatch-log-group-no-retention", "low", "aws_cloudwatch_log_group", "Log group has no retention period", "Logs are kept forever or removed ad hoc.",
      "Set retention_in_days.", Absent("retention_in_days", 365))
    e("guardduty-detector-disabled", "medium", "aws_guardduty_detector", "GuardDuty detector is disabled", "Threat detection is off.",
      "Set enable = true.", Eq("enable", False, True))
    e("wafv2-no-metrics", "low", "aws_wafv2_web_acl", "WAF web ACL has no CloudWatch metrics", "Blocked traffic cannot be monitored.",
      "Set cloudwatch_metrics_enabled = true.", NotTrue("visibility_config[].cloudwatch_metrics_enabled"))
    e("wafv2-no-sampled-requests", "low", "aws_wafv2_web_acl", "WAF web ACL does not sample requests", "Rule matches cannot be inspected.",
      "Set sampled_requests_enabled = true.", NotTrue("visibility_config[].sampled_requests_enabled"))
    # ---- IAM ----
    pol_star("iam-policy-allow-all-actions", "aws_iam_policy", "policy", "IAM policy allows all actions")
    pol_star("iam-role-policy-allow-all-actions", "aws_iam_role_policy", "policy", "IAM role policy allows all actions")
    pol_star("iam-user-policy-allow-all-actions", "aws_iam_user_policy", "policy", "IAM user policy allows all actions")
    pol_star("iam-group-policy-allow-all-actions", "aws_iam_group_policy", "policy", "IAM group policy allows all actions")
    wildcard_principal("iam-role-trust-wildcard-principal", "aws_iam_role", "assume_role_policy", "IAM role can be assumed by any principal")
    e("iam-user-inline-policy", "low", "aws_iam_user_policy", "IAM policy is attached directly to a user", "User-level policies are hard to review.",
      "Attach policies to groups or roles.", Always("aws_iam_group_policy"))
    e("iam-user-policy-attachment", "low", "aws_iam_user_policy_attachment", "Managed policy is attached directly to a user",
      "User-level policies are hard to review.", "Attach policies to groups or roles.", Always("aws_iam_group_policy_attachment"))
    e("iam-password-min-length", "medium", "aws_iam_account_password_policy", "Password policy minimum length is below 14",
      "Short passwords are easier to guess.", "Set minimum_password_length to 14 or more.", Lt("minimum_password_length", 14, 8))
    e("iam-password-no-symbols", "low", "aws_iam_account_password_policy", "Password policy does not require symbols",
      "Simple passwords are easier to guess.", "Set require_symbols = true.", NotTrue("require_symbols"))
    e("iam-password-no-numbers", "low", "aws_iam_account_password_policy", "Password policy does not require numbers",
      "Simple passwords are easier to guess.", "Set require_numbers = true.", NotTrue("require_numbers"))
    e("iam-password-no-uppercase", "low", "aws_iam_account_password_policy", "Password policy does not require uppercase letters",
      "Simple passwords are easier to guess.", "Set require_uppercase_characters = true.", NotTrue("require_uppercase_characters"))
    e("iam-password-no-lowercase", "low", "aws_iam_account_password_policy", "Password policy does not require lowercase letters",
      "Simple passwords are easier to guess.", "Set require_lowercase_characters = true.", NotTrue("require_lowercase_characters"))
    e("iam-password-reuse-allowed", "low", "aws_iam_account_password_policy", "Password policy allows quick reuse",
      "Reused passwords weaken rotation.", "Set password_reuse_prevention to 24.", Lt("password_reuse_prevention", 24, 3))
    e("iam-password-long-lifetime", "low", "aws_iam_account_password_policy", "Password policy allows passwords older than 90 days",
      "Old passwords have had more time to leak.", "Set max_password_age to 90 or less.", Gt("max_password_age", 90, 365, 90))
    # ---- compute services ----
    e("ecr-mutable-tags", "medium", "aws_ecr_repository", "ECR image tags are mutable", "A tag can be moved to different content.",
      "Set image_tag_mutability = IMMUTABLE.", NotIn("image_tag_mutability", ["IMMUTABLE"], "MUTABLE", absent_fails=True))
    e("ecr-no-scan-on-push", "medium", "aws_ecr_repository", "ECR repository does not scan on push", "Vulnerable images go unnoticed.",
      "Set scan_on_push = true.", NotTrue("image_scanning_configuration[].scan_on_push"))
    e("ecr-no-kms", "low", "aws_ecr_repository", "ECR repository does not use KMS encryption", "Images use a service key.",
      "Set encryption_configuration.encryption_type = KMS.", NotIn("encryption_configuration[].encryption_type", ["KMS"], "AES256", absent_fails=True))
    e("ecs-host-network-mode", "medium", "aws_ecs_task_definition", "ECS task uses host networking", "Containers share the host network stack.",
      "Use awsvpc or bridge mode.", Eq("network_mode", "host", "awsvpc"))
    e("ecs-privileged-container", "high", "aws_ecs_task_definition", "ECS container runs privileged", "A privileged container has host-level access.",
      "Remove privileged from the container definition.",
      Re("container_definitions", r'"privileged"\s*:\s*true', '$raw:"[{\\"name\\":\\"a\\",\\"privileged\\":true}]"', '$raw:"[{\\"name\\":\\"a\\",\\"privileged\\":false}]"'))
    e("ecs-efs-no-transit-encryption", "medium", "aws_ecs_task_definition", "ECS EFS volume has no in-transit encryption", "NFS traffic can be read on the network.",
      "Set transit_encryption = ENABLED.",
      NotIn("volume[].efs_volume_configuration[].transit_encryption", ["ENABLED"], "DISABLED"))
    e("ecs-service-public-ip", "medium", "aws_ecs_service", "ECS service assigns public IPs", "Tasks become reachable from the internet.",
      "Set assign_public_ip = false.", IsTrue("network_configuration[].assign_public_ip"))
    e("eks-public-endpoint", "medium", "aws_eks_cluster", "EKS API endpoint is public", "The API server is reachable from the internet.",
      "Set endpoint_public_access = false.", NotFalse("vpc_config[].endpoint_public_access"))
    e("eks-public-access-open-cidr", "high", "aws_eks_cluster", "EKS public endpoint is open to all addresses", "Anyone can reach the API server.",
      "Restrict public_access_cidrs.", Eq("vpc_config[].public_access_cidrs[*]", "0.0.0.0/0", "10.0.0.0/8"))
    e("eks-no-control-plane-logs", "medium", "aws_eks_cluster", "EKS control plane logging is off", "API and audit activity is not recorded.",
      "Set enabled_cluster_log_types.", Absent("enabled_cluster_log_types", ["api", "audit"]))
    e("eks-no-secrets-encryption", "high", "aws_eks_cluster", "EKS secrets are not encrypted with KMS", "Secrets are stored base64 encoded only.",
      "Add encryption_config for secrets.", Absent("encryption_config[]", {"resources": ["secrets"]}))
    e("lambda-no-tracing", "low", "aws_lambda_function", "Lambda tracing is off", "Requests cannot be traced end to end.",
      "Set tracing_config.mode = Active.", NotIn("tracing_config[].mode", ["Active"], "PassThrough", absent_fails=True))
    e("lambda-permission-any-principal", "high", "aws_lambda_permission", "Lambda permission allows any principal", "Anyone can invoke the function.",
      "Name the calling service or account.", Eq("principal", "*", "apigateway.amazonaws.com"))
    e("lambda-url-no-auth", "high", "aws_lambda_function_url", "Lambda function URL has no authorization", "Anyone on the internet can invoke the function.",
      "Set authorization_type = AWS_IAM.", Eq("authorization_type", "NONE", "AWS_IAM"))
    e("sagemaker-notebook-internet", "high", "aws_sagemaker_notebook_instance", "SageMaker notebook has direct internet access",
      "Notebook traffic bypasses VPC controls.", "Set direct_internet_access = Disabled.", Eq("direct_internet_access", "Enabled", "Disabled"))
    e("sagemaker-notebook-root", "medium", "aws_sagemaker_notebook_instance", "SageMaker notebook grants root access",
      "Users can change the notebook host.", "Set root_access = Disabled.", Eq("root_access", "Enabled", "Disabled"))
    e("sagemaker-notebook-no-cmk", "medium", "aws_sagemaker_notebook_instance", "SageMaker notebook volume has no customer managed key",
      "The volume uses a service key.", "Set kms_key_id.", Absent("kms_key_id", "arn:aws:kms:eu-west-1:111122223333:key/abc"))
    # ---- search ----
    for t, nm in [("aws_elasticsearch_domain", "Elasticsearch"), ("aws_opensearch_domain", "OpenSearch")]:
        s = "es" if "elastic" in t else "os"
        e(f"{s}-no-encryption-at-rest", "high", t, f"{nm} domain has no encryption at rest", "Unencrypted storage exposes data at rest.",
          "Set encrypt_at_rest.enabled = true.", NotTrue("encrypt_at_rest[].enabled"))
        e(f"{s}-no-node-to-node-encryption", "high", t, f"{nm} domain has no node-to-node encryption", "Cluster traffic can be read on the network.",
          "Set node_to_node_encryption.enabled = true.", NotTrue("node_to_node_encryption[].enabled"))
        e(f"{s}-https-not-enforced", "high", t, f"{nm} domain does not enforce HTTPS", "Clients can connect without TLS.",
          "Set domain_endpoint_options.enforce_https = true.", NotTrue("domain_endpoint_options[].enforce_https"))
        e(f"{s}-old-tls-policy", "medium", t, f"{nm} domain allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
          "Set tls_security_policy = Policy-Min-TLS-1-2-2019-07.",
          Eq("domain_endpoint_options[].tls_security_policy", "Policy-Min-TLS-1-0-2019-07", "Policy-Min-TLS-1-2-2019-07"))
    # ---- edge & API ----
    emit_custom(CL, "lb-listener-plain-http", "high", "Load balancer listener uses plain HTTP", "Traffic is not encrypted and can be read or changed.",
                "Redirect HTTP to HTTPS or use an HTTPS listener.",
                '''
deny contains res if {
	input.type in {"aws_lb_listener", "aws_alb_listener"}
	input.attributes.protocol == "HTTP"
	not any_redirect
	res := {"msg": sprintf("%s: listener uses plain HTTP without a redirect", [input.address])}
}

any_redirect if {
	some a in input.attributes.default_action
	a.type == "redirect"
}
''', 'resource "aws_lb_listener" "main" {\n  protocol = "HTTP"\n  port     = 80\n  default_action {\n    type = "forward"\n  }\n}\n',
                'resource "aws_lb_listener" "main" {\n  protocol = "HTTP"\n  port     = 80\n  default_action {\n    type = "redirect"\n  }\n}\n')
    e("lb-listener-old-tls-policy", "high", ["aws_lb_listener", "aws_alb_listener"], "Load balancer listener uses an outdated TLS policy",
      "Old protocol versions have known weaknesses.", "Use a TLS 1.2 or newer policy.",
      Re("ssl_policy", r"^ELBSecurityPolicy-(2015|2016|TLS-1-0|TLS-1-1)", "ELBSecurityPolicy-2016-08", "ELBSecurityPolicy-TLS13-1-2-2021-06"))
    e("lb-internet-facing", "low", ["aws_lb", "aws_alb"], "Load balancer is internet facing", "The load balancer accepts traffic from the internet.",
      "Set internal = true unless the service must be public.", NotTrue("internal"))
    e("lb-keeps-invalid-headers", "medium", ["aws_lb", "aws_alb"], "Load balancer forwards invalid HTTP headers",
      "Malformed headers can enable request smuggling.", "Set drop_invalid_header_fields = true.", NotTrue("drop_invalid_header_fields"))
    e("lb-no-deletion-protection", "low", ["aws_lb", "aws_alb"], "Load balancer has no deletion protection", "The load balancer can be deleted by one API call.",
      "Set enable_deletion_protection = true.", NotTrue("enable_deletion_protection"))
    e("elb-listener-plain-http", "medium", "aws_elb", "Classic load balancer listener uses HTTP", "Traffic is not encrypted.",
      "Use an HTTPS or SSL listener.", Eq("listener[].lb_protocol", "http", "https"))
    e("cloudfront-allows-http", "high", "aws_cloudfront_distribution", "CloudFront allows plain HTTP", "Viewers can fetch content without TLS.",
      "Set viewer_protocol_policy to redirect-to-https or https-only.",
      Eq("default_cache_behavior[].viewer_protocol_policy", "allow-all", "redirect-to-https"))
    e("cloudfront-no-waf", "low", "aws_cloudfront_distribution", "CloudFront has no web ACL", "Requests are not filtered by a WAF.",
      "Set web_acl_id.", Absent("web_acl_id", "arn:aws:wafv2:us-east-1:111122223333:global/webacl/a/b"))
    e("cloudfront-old-tls", "medium", "aws_cloudfront_distribution", "CloudFront allows TLS older than 1.2", "Old protocol versions have known weaknesses.",
      "Set minimum_protocol_version to TLSv1.2_2021.",
      NotIn("viewer_certificate[].minimum_protocol_version", ["TLSv1.2_2018", "TLSv1.2_2019", "TLSv1.2_2021"], "TLSv1", absent_fails=True))
    e("cloudfront-no-access-logs", "low", "aws_cloudfront_distribution", "CloudFront has no access logging", "Requests cannot be audited.",
      "Add logging_config.", Absent("logging_config[]", {"bucket": "logs.s3.amazonaws.com"}))
    e("apigw-stage-no-access-logs", "low", "aws_api_gateway_stage", "API Gateway stage has no access logs", "Requests cannot be audited.",
      "Add access_log_settings.", Absent("access_log_settings[]", {"destination_arn": "arn:aws:logs:eu-west-1:111122223333:log-group:a"}))
    e("apigw-stage-no-tracing", "low", "aws_api_gateway_stage", "API Gateway stage has tracing off", "Requests cannot be traced.",
      "Set xray_tracing_enabled = true.", NotTrue("xray_tracing_enabled"))
    e("apigw-method-no-auth", "medium", "aws_api_gateway_method", "API Gateway method has no authorization", "Anyone can call the method.",
      "Set authorization to AWS_IAM, COGNITO_USER_POOLS or CUSTOM.", Eq("authorization", "NONE", "AWS_IAM"),
      when=[("http_method", ["GET", "POST", "PUT", "DELETE", "PATCH", "ANY"])])
    e("apigw-domain-old-tls", "medium", "aws_api_gateway_domain_name", "API Gateway domain allows TLS 1.0", "Old protocol versions have known weaknesses.",
      "Set security_policy = TLS_1_2.", NotIn("security_policy", ["TLS_1_2"], "TLS_1_0", absent_fails=True))
    e("ami-ebs-unencrypted", "high", "aws_ami", "AMI snapshot is not encrypted", "Instances launched from the image expose data at rest.",
      "Set encrypted = true on ebs_block_device.", Falsy("ebs_block_device[].encrypted"))
