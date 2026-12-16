# Security graph

The security graph stores what Bellu Code knows about an environment as entities (nodes)
and relations (edges). Each source of facts (core, aws, gcp, azure, k8s, code, posture,
ai, correlator) declares the kinds and relation types it writes. The declarations are merged
into one immutable registry when the server starts. A bad declaration stops the merge and
names every rule it breaks.

## Per-source registry

Each source declares its kinds, types, relations, collection categories and finding types in
its own `*schema` package. The check in `internal/graph/schema` merges them. It runs the
single-source rules first and then compares every pair of sources.

- A kind has a name, a description, one of nine Overview categories, and 1 to 16 identity
  attributes. Identity attribute order is part of the kind's meaning.
- Identity attributes never use secret-looking names (`secret`, `token`, `password`,
  `credential`, `private`, `hash`, `api_key`) or the name `data`.
- Descriptions are not blank and have at most 500 characters.
- Two sources may not declare the same kind or the same relation, except for the generic
  relations listed under Naming convention.

### Naming convention

Names match `[a-z][a-z0-9_]*` and have at most 64 characters. Outside `core`, every kind and
relation name starts with the source's prefix, for example `aws_` for the aws source.
Generic relations keep one meaning in every source and need no prefix: `owned_by`, `runs_on`,
`on`, `uses`, `attached_to`, `depends_on`, `mounts`, `resolves_to`, `found_in`,
`contained_in`, `affected_by`, `same_as` and `likely_same_as`. Migrated kinds named
`package` and `vulnerability` are exempt as well.

### Direction_Rule

Every relation declares an impact direction. `forward` means failure or compromise of the
from end impacts the to end. `reverse` means failure or compromise of the to end impacts the
from end. If two sources declare the same generic relation, they must agree on the direction.

### Edge_Attributes

Every relation carries three optional attributes: `evidence` (string), `confidence`
(`extracted` or `inferred`) and `observed_at` (RFC 3339 time). The relation declaration sets
the default confidence. Two sources that share a generic relation must use the same default.

### Reified_Node rule

A fact that needs attributes beyond the Edge_Attributes is stored as a node of its own, with
a relation to each end, instead of as a relation with extra fields.

## Roadmap

Each collection category is either `implemented`, which means a collector exists, or
`registered-only`, which means the category is declared and a future collector needs the
listed read operations. The table is generated; refresh it with
`go test ./internal/graph/schema -update`.

<!-- roadmap:start -->
| Category | Status | Read operations a collector needs |
| --- | --- | --- |
| `ai_assets` | implemented | none |
| `azure_ai` | implemented | none |
| `azure_compute` | implemented | none |
| `azure_data` | implemented | none |
| `azure_identity` | implemented | none |
| `azure_network` | implemented | none |
| `azure_ownership` | implemented | none |
| `bskg` | implemented | none |
| `compute` | registered-only | `autoscaling:DescribeAutoScalingGroups`, `ec2:DescribeImages`, `ec2:DescribeLaunchTemplates`, `ecs:DescribeServices`, `ecs:DescribeTasks`, `ecs:ListClusters`, `ecs:ListTasks`, `eks:DescribeCluster`, `eks:ListClusters`, `eks:ListNodegroups`, `iam:ListInstanceProfiles`, `lambda:ListLayers` |
| `controls` | registered-only | `cloudtrail:DescribeTrails`, `config:DescribeConfigRules`, `config:DescribeConfigurationRecorders`, `guardduty:GetFindings`, `guardduty:ListDetectors`, `guardduty:ListFindings`, `inspector2:ListFindings`, `securityhub:GetFindings`, `wafv2:ListWebACLs` |
| `data` | registered-only | `dynamodb:DescribeTable`, `dynamodb:ListTables`, `ec2:DescribeSnapshots`, `ec2:DescribeVolumes`, `elasticfilesystem:DescribeFileSystems`, `kms:DescribeKey`, `kms:ListAliases`, `kms:ListKeys`, `rds:DescribeDBClusters`, `s3:GetBucketEncryption`, `s3:GetBucketPolicy`, `secretsmanager:ListSecrets`, `ssm:DescribeParameters` |
| `dns` | registered-only | `route53:ListHostedZones`, `route53:ListResourceRecordSets` |
| `gcp_compute` | registered-only | `compute.instances.list`, `container.clusters.list` |
| `gcp_data` | registered-only | `sql.instances.list`, `storage.buckets.list` |
| `gcp_identity` | registered-only | `cloudresourcemanager.projects.getIamPolicy`, `iam.serviceAccounts.list` |
| `gcp_network` | registered-only | `compute.firewalls.list`, `compute.networks.list`, `compute.subnetworks.list` |
| `gcp_ownership` | registered-only | `cloudresourcemanager.projects.get` |
| `identity` | registered-only | `iam:GetAccountAuthorizationDetails`, `iam:GetPolicyVersion`, `iam:GetRole`, `iam:ListGroups`, `iam:ListPolicies`, `iam:ListUsers` |
| `network` | implemented | none |
| `ownership` | registered-only | `organizations:DescribeOrganization`, `organizations:ListAccountsForParent`, `organizations:ListOrganizationalUnitsForParent`, `organizations:ListPolicies`, `organizations:ListRoots`, `organizations:ListTargetsForPolicy` |
| `workloads` | implemented | none |
<!-- roadmap:end -->
