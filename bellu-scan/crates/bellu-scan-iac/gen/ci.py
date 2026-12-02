"""Writes the CI pipeline Rego rules and fixtures in rules/iac/ci (task 21.20).

Original rule text written from the platform documentation of GitHub Actions,
GitLab CI, Azure Pipelines, CircleCI and Bitbucket Pipelines. Run from any
directory: python3 crates/bellu-scan-iac/gen/ci.py
"""
import json
import os
import sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compliance
D = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "rules", "iac", "ci")
os.makedirs(D, exist_ok=True)
ALL='github-actions, gitlab-ci, azure-pipelines, circleci, bitbucket-pipelines'
def rule(slug, rid, pkg, sev, title, desc, res, inputs, body, fail, passing, kind='misconfiguration'):
    comp = compliance.controls(rid)
    comp_line = f"#   compliance: [{', '.join(json.dumps(c) for c in comp)}]\n" if comp else ''
    head=f'''# METADATA
# title: "{title}"
# custom:
#   id: {rid}
#   severity: {sev}
#   description: "{desc}"
#   resolution: "{res}"
#   author: bellu-scan-maintainers
#   source: bellu-code-team
#   kind: {kind}
#   inputs: [{inputs}]
{comp_line}package bellu.iac.{pkg}
import rego.v1
'''
    open(f'{D}/{slug}.rego','w').write(head+body.lstrip('\n'))
    open(f'{D}/{slug}.fail.yaml','w').write(fail.lstrip('\n'))
    open(f'{D}/{slug}.pass.yaml','w').write(passing.lstrip('\n'))

SHA='b4ffde65f46336ab88eb53be808477a3936bae11'
GHA_HEAD='''name: ci
on: [push]
'''
def gha(on, jobs):
    return f'name: ci\non: {on}\n{jobs}'

# ---------- GitHub Actions
rule('gha-action-not-pinned','iac.ci.gha-action-not-pinned','ci.gha_action_not_pinned','high',
 'GitHub Action is not pinned to a full commit SHA',
 'A `uses:` reference to an action or reusable workflow is not pinned to a full 40-character commit SHA. A tag or branch can be moved, so the workflow can run code that was never reviewed.',
 'Pin the reference to the full commit SHA of a reviewed release, for example `owner/repo@<40 hex>`, and keep the version in a comment.',
 'github-actions','''
deny contains res if {
	some img in input.ci_images
	img.kind in {"action", "workflow"}
	not pinned(img.ref)
	res := {
		"msg": sprintf("%s is not pinned to a full commit SHA", [img.ref]),
		"path": img.at,
	}
}

pinned(ref) if regex.match(`@[0-9a-fA-F]{40}$`, ref)
''',
gha('[push]','''jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: ./.github/actions/local
'''),
gha('[push]',f'''jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@{SHA}
      - uses: ./.github/actions/local
  call:
    uses: org/repo/.github/workflows/build.yml@{SHA}
'''))

rule('gha-pull-request-target-checkout','iac.ci.gha-pull-request-target-checkout','ci.gha_pull_request_target_checkout','critical',
 'pull_request_target workflow checks out the pull request head',
 'A workflow with the `pull_request_target` trigger checks out code from the pull request head. That workflow runs with write access and secrets, so code from a fork runs with them.',
 'Check out the base ref only, or move the work to a `pull_request` workflow. If the head is needed, build it in a separate unprivileged workflow.',
 'github-actions','''
head_ref := `github\\.event\\.pull_request\\.head\\.|github\\.head_ref|refs/pull/|github\\.event\\.workflow_run\\.head_`

triggers contains t if {
	is_string(input["on"])
	t := input["on"]
}

triggers contains t if {
	is_array(input["on"])
	some t in input["on"]
}

triggers contains t if {
	is_object(input["on"])
	some t, _ in input["on"]
}

deny contains res if {
	"pull_request_target" in triggers
	some id, job in input.jobs
	some i, step in object.get(job, "steps", [])
	startswith(step.uses, "actions/checkout")
	some key in ["ref", "repository"]
	ref := step["with"][key]
	is_string(ref)
	regex.match(head_ref, ref)
	res := {
		"msg": sprintf("job %s checks out the pull request head (%s)", [id, ref]),
		"path": ["jobs", id, "steps", i, "with", key],
	}
}

deny contains res if {
	"pull_request_target" in triggers
	some id, job in input.jobs
	some i, step in object.get(job, "steps", [])
	is_string(step.run)
	regex.match(`gh\\s+pr\\s+checkout`, step.run)
	res := {
		"msg": sprintf("job %s checks out the pull request with gh", [id]),
		"path": ["jobs", id, "steps", i, "run"],
	}
}
''',
gha('\n  pull_request_target:\n    types: [opened]','''jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          ref: ${{ github.event.pull_request.head.sha }}
'''),
gha('\n  pull_request_target:\n    types: [opened]','''jobs:
  label:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: echo labeled
'''))

UNTRUSTED = r"""\\$\\{\\{[^}]*(github\\.head_ref|github\\.event\\.(issue\\.(title|body)|pull_request\\.(title|body|head\\.ref|head\\.label|head\\.repo\\.default_branch)|comment\\.body|review\\.body|review_comment\\.body|discussion\\.(title|body)|pages\\.[^}]*page_name|commits\\.[^}]*(message|author\\.(email|name))|head_commit\\.(message|author\\.(email|name))|workflow_run\\.(head_branch|display_title|head_commit\\.(message|author\\.(email|name)))|release\\.(name|body)))[^}]*\\}\\}"""
UNTRUSTED = UNTRUSTED.replace("\\\\","\\")
rule('gha-expression-injection','iac.ci.gha-expression-injection','ci.gha_expression_injection','high',
 'Untrusted expression is interpolated into a shell script',
 'A `run` step (or a github-script `script`) interpolates a `${{ }}` expression that an outside user controls, such as an issue title or a branch name. The value is pasted into the script before it runs, so it can inject commands.',
 'Pass the value through an environment variable and read it in the script as a quoted shell variable, for example `env: TITLE: ${{ github.event.pull_request.title }}` and `\\"$TITLE\\"`.',
 'github-actions',f'''
untrusted := `{UNTRUSTED}`

deny contains res if {{
	some s in input.ci_scripts
	regex.match(untrusted, s.text)
	res := {{
		"msg": "the script interpolates an untrusted expression",
		"path": s.at,
	}}
}}
''',
gha('[pull_request]','''jobs:
  greet:
    runs-on: ubuntu-latest
    steps:
      - run: echo "${{ github.event.pull_request.title }}"
'''),
gha('[pull_request]','''jobs:
  greet:
    runs-on: ubuntu-latest
    steps:
      - env:
          TITLE: ${{ github.event.pull_request.title }}
        run: echo "$TITLE"
      - run: echo "${{ github.event.pull_request.number }}"
'''))

rule('gha-write-all-permissions','iac.ci.gha-write-all-permissions','ci.gha_write_all_permissions','high',
 'Workflow grants write-all permissions',
 'The workflow or a job sets `permissions: write-all`, so the token can change every part of the repository.',
 'Grant only the scopes the job needs, for example `permissions: contents: read`.',
 'github-actions','''
deny contains res if {
	input.permissions == "write-all"
	res := {
		"msg": "the workflow sets permissions to write-all",
		"path": ["permissions"],
	}
}

deny contains res if {
	some id, job in input.jobs
	job.permissions == "write-all"
	res := {
		"msg": sprintf("job %s sets permissions to write-all", [id]),
		"path": ["jobs", id, "permissions"],
	}
}
''',
gha('[push]','''permissions: write-all
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
'''),
gha('[push]','''permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
'''))

rule('gha-no-permissions','iac.ci.gha-no-permissions','ci.gha_no_permissions','medium',
 'Workflow does not limit token permissions',
 'Neither the workflow nor the job sets a `permissions` key, so the token gets the repository default, which can be read and write.',
 'Add a top-level `permissions:` block with the least scopes the workflow needs, for example `contents: read`.',
 'github-actions','''
deny contains res if {
	not input.permissions
	some id, job in input.jobs
	not job.permissions
	res := {
		"msg": sprintf("job %s has no permissions key and the workflow sets none", [id]),
		"path": ["jobs", id],
	}
}
''',
gha('[push]','''jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
'''),
gha('[push]','''jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - run: make
'''))

rule('gha-secrets-inherit','iac.ci.gha-secrets-inherit','ci.gha_secrets_inherit','medium',
 'Reusable workflow inherits all secrets',
 'A job that calls a reusable workflow sets `secrets: inherit`, which hands every secret of the caller to the called workflow.',
 'Pass only the secrets the called workflow needs, by name.',
 'github-actions','''
deny contains res if {
	some id, job in input.jobs
	job.secrets == "inherit"
	res := {
		"msg": sprintf("job %s passes all secrets to the called workflow", [id]),
		"path": ["jobs", id, "secrets"],
	}
}
''',
gha('[push]','''jobs:
  call:
    uses: org/repo/.github/workflows/build.yml@main
    secrets: inherit
'''),
gha('[push]','''jobs:
  call:
    uses: org/repo/.github/workflows/build.yml@main
    secrets:
      token: ${{ secrets.TOKEN }}
'''))

rule('gha-self-hosted-runner','iac.ci.gha-self-hosted-runner','ci.gha_self_hosted_runner','high',
 'Self-hosted runner runs code from untrusted triggers',
 'A job runs on a self-hosted runner and the workflow can be triggered by pull requests, issue comments or other workflows. Code from outside the team can then run on a machine inside your network, and the runner keeps state between jobs.',
 'Use GitHub-hosted runners for these triggers, or use ephemeral runners in an isolated network that only run reviewed code.',
 'github-actions','''
risky := {"pull_request", "pull_request_target", "issue_comment", "workflow_run", "issues", "fork"}

triggers contains t if {
	is_string(input["on"])
	t := input["on"]
}

triggers contains t if {
	is_array(input["on"])
	some t in input["on"]
}

triggers contains t if {
	is_object(input["on"])
	some t, _ in input["on"]
}

self_hosted(r) if r == "self-hosted"

self_hosted(r) if {
	is_array(r)
	some x in r
	x == "self-hosted"
}

self_hosted(r) if {
	is_object(r)
	is_array(r.labels)
	some x in r.labels
	x == "self-hosted"
}

deny contains res if {
	some t in triggers
	t in risky
	some id, job in input.jobs
	self_hosted(job["runs-on"])
	res := {
		"msg": sprintf("job %s runs on a self-hosted runner and the workflow runs on %s", [id, t]),
		"path": ["jobs", id, "runs-on"],
	}
}
''',
gha('[pull_request]','''jobs:
  build:
    runs-on: [self-hosted, linux]
    steps:
      - run: make
'''),
gha('[push]','''jobs:
  build:
    runs-on: [self-hosted, linux]
    steps:
      - run: make
'''))

rule('gha-unsecure-commands','iac.ci.gha-unsecure-commands','ci.gha_unsecure_commands','high',
 'Deprecated unsecure workflow commands are enabled',
 'The workflow sets ACTIONS_ALLOW_UNSECURE_COMMANDS to true. That turns the set-env and add-path commands back on, and any log line that a user controls can then set environment variables.',
 'Remove the variable and use the GITHUB_ENV and GITHUB_PATH files instead.',
 'github-actions','''
deny contains res if {
	some v in input.ci_variables
	v.name == "ACTIONS_ALLOW_UNSECURE_COMMANDS"
	lower(v.value) == "true"
	res := {
		"msg": "ACTIONS_ALLOW_UNSECURE_COMMANDS is set to true",
		"path": v.at,
	}
}
''',
gha('[push]','''env:
  ACTIONS_ALLOW_UNSECURE_COMMANDS: true
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
'''),
gha('[push]','''jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - run: make
'''))

# ---------- shared
rule('image-floating-tag','iac.ci.image-floating-tag','ci.image_floating_tag','medium',
 'CI image has no fixed version',
 'A container image used by the pipeline has no tag, or uses a moving tag such as latest, current or edge, and no digest. A new image can change the build without any change in the repository.',
 'Pin the image to a version tag and, for release pipelines, to its sha256 digest.',
 ALL,'''
kinds := {"image", "service", "container", "machine", "docker"}

templated(ref) if regex.match(`[$<{%]`, ref)

has_tag(ref) if regex.match(`:[^/:]+$`, ref)

floating(ref) if not has_tag(ref)

floating(ref) if regex.match(`:(latest|current|edge)$`, ref)

deny contains res if {
	some img in input.ci_images
	img.kind in kinds
	not contains(img.ref, "@sha256:")
	not templated(img.ref)
	floating(img.ref)
	res := {
		"msg": sprintf("image %s has no fixed version", [img.ref]),
		"path": img.at,
	}
}
''',
'''
image: node
stages: [build]
build:
  stage: build
  script:
    - npm ci
''',
'''
image: node:20.11.1
stages: [build]
build:
  stage: build
  script:
    - npm ci
''')

rule('plain-secret-variable','iac.ci.plain-secret-variable','ci.plain_secret_variable','high',
 'Secret is set as a plain variable in the pipeline file',
 'A variable whose name suggests a password, token or key has a literal value in the pipeline file. Anyone who can read the repository can read the value, and it stays in the history.',
 'Store the value in the secret store of the CI service and reference it by name. Rotate the value that was committed.',
 ALL,'''
secret_name := `(?i)(password|passwd|secret|token|api_?key|private_?key|access_?key)`

reference(v) if regex.match(`^\\s*$|^\\s*\\$|\\$\\{\\{|\\$\\(|<<|^\\s*<`, v)

deny contains res if {
	some v in input.ci_variables
	v.kind in {"string", "number"}
	regex.match(secret_name, v.name)
	not reference(v.value)
	res := {
		"msg": sprintf("variable %s holds a literal value", [v.name]),
		"path": v.at,
	}
}
''',
'''
stages: [deploy]
variables:
  DB_PASSWORD: hunter2hunter2
deploy:
  stage: deploy
  script:
    - ./deploy.sh
''',
'''
stages: [deploy]
variables:
  DB_PASSWORD: $VAULT_DB_PASSWORD
  REGION: eu-west-1
deploy:
  stage: deploy
  script:
    - ./deploy.sh
''')

rule('dind-service','iac.ci.dind-service','ci.dind_service','medium',
 'Pipeline starts a Docker-in-Docker service',
 'A pipeline service or container runs Docker-in-Docker. That image needs a privileged container, and a job that can start it can escape to the host runner.',
 'Build images with a daemonless tool such as Kaniko or Buildah, or use a remote build service, so that no privileged container is needed.',
 ALL,'''
deny contains res if {
	some img in input.ci_images
	img.kind in {"image", "service", "container"}
	regex.match(`dind`, img.ref)
	res := {
		"msg": sprintf("%s needs a privileged container", [img.ref]),
		"path": img.at,
	}
}
''',
'''
image: docker:24.0.7
services:
  - docker:24.0.7-dind
build:
  script:
    - docker build .
''',
'''
image: gcr.io/kaniko-project/executor:v1.19.2-debug
build:
  script:
    - /kaniko/executor --context .
''')

# ---------- GitLab
rule('gitlab-include-unpinned','iac.ci.gitlab-include-unpinned','ci.gitlab_include_unpinned','medium',
 'GitLab include is not pinned',
 'An `include:` takes a file from another project without a fixed ref, from a branch, from an http URL or from a raw branch URL. The included jobs can change without any change in this repository.',
 'Pin `ref:` to a full commit SHA or a protected tag, and avoid remote URLs, or pin them to a commit.',
 'gitlab-ci','''
branches := {"main", "master", "HEAD", "develop", "dev", "trunk", "latest", "stable"}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "project"
	not is_string(inc.ref)
	res := {
		"msg": sprintf("include of %s has no ref", [inc.target]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind in {"project", "component"}
	is_string(inc.ref)
	inc.ref in branches
	res := {
		"msg": sprintf("include of %s follows the branch %s", [inc.target, inc.ref]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "component"
	is_string(inc.ref)
	regex.match(`^~`, inc.ref)
	res := {
		"msg": sprintf("include of %s follows a moving version", [inc.target]),
		"path": inc.at,
	}
}

deny contains res if {
	some inc in input.ci_includes
	inc.kind == "remote"
	regex.match(`^http://|/(main|master|HEAD|develop)/`, inc.target)
	res := {
		"msg": sprintf("remote include %s is not pinned", [inc.target]),
		"path": inc.at,
	}
}
''',
'''
include:
  - project: group/templates
    file: /ci/build.yml
stages: [build]
build:
  stage: build
  script:
    - make
''',
'''
include:
  - project: group/templates
    ref: 6f1c1ca5d9f2e2a8f9e0f0c8a8a3f1e7b9d4c5a2
    file: /ci/build.yml
stages: [build]
build:
  stage: build
  script:
    - make
''')

rule('gitlab-script-eval-untrusted-var','iac.ci.gitlab-script-eval-untrusted-var','ci.gitlab_script_eval_untrusted_var','high',
 'GitLab script passes a user-controlled variable to a shell',
 'A script runs `eval` or `sh -c` with a predefined variable that a user controls, such as the commit message or the branch name. The value is run as shell code, so a crafted commit or branch name can run commands in the job.',
 'Do not evaluate the value. Quote it as a plain argument, and check it against an allow list first if the script must branch on it.',
 'gitlab-ci','''
runner := `(^|[\\s;&|(])eval\\b|\\b(sh|bash|zsh|dash)\\s+-c\\b`

untrusted := `\\$\\{?CI_(COMMIT_(MESSAGE|TITLE|DESCRIPTION|REF_NAME|BRANCH|TAG_MESSAGE)|MERGE_REQUEST_(TITLE|DESCRIPTION|SOURCE_BRANCH_NAME)|EXTERNAL_PULL_REQUEST_SOURCE_BRANCH_NAME)\\b`

deny contains res if {
	some s in input.ci_scripts
	regex.match(runner, s.text)
	regex.match(untrusted, s.text)
	res := {
		"msg": "the script runs a user-controlled variable as shell code",
		"path": s.at,
	}
}
''',
'''
stages: [build]
build:
  stage: build
  script:
    - eval "make release-$CI_COMMIT_BRANCH"
''',
'''
stages: [build]
build:
  stage: build
  script:
    - echo "building $CI_COMMIT_BRANCH"
    - make release
''')

# ---------- Azure
rule('azure-repository-unpinned','iac.ci.azure-repository-unpinned','ci.azure_repository_unpinned','medium',
 'Azure Pipelines repository resource is not pinned',
 'A repository resource has no `ref`, or follows a branch. Templates and scripts from that repository can change without any change in this pipeline.',
 'Set `ref` to a tag, for example `refs/tags/v1.2.3`, and protect the tag in the other repository.',
 'azure-pipelines','''
deny contains res if {
	some i, repo in input.resources.repositories
	not repo.ref
	res := {
		"msg": sprintf("repository %s has no ref", [object.get(repo, "repository", "")]),
		"path": ["resources", "repositories", i],
	}
}

deny contains res if {
	some i, repo in input.resources.repositories
	is_string(repo.ref)
	regex.match(`^(refs/heads/)?(main|master|develop|dev|trunk)$|^refs/heads/`, repo.ref)
	res := {
		"msg": sprintf("repository %s follows the branch %s", [object.get(repo, "repository", ""), repo.ref]),
		"path": ["resources", "repositories", i, "ref"],
	}
}
''',
'''
trigger: [main]
resources:
  repositories:
    - repository: templates
      type: git
      name: org/templates
steps:
  - script: echo hi
''',
'''
trigger: [main]
resources:
  repositories:
    - repository: templates
      type: git
      name: org/templates
      ref: refs/tags/v1.2.3
steps:
  - script: echo hi
''')

rule('azure-script-macro-injection','iac.ci.azure-script-macro-injection','ci.azure_script_macro_injection','high',
 'Azure script expands a user-controlled macro',
 'A script step uses a `$(...)` macro for a branch name, a commit message or a requester. Azure Pipelines pastes the value into the script text before the shell starts, so a crafted branch name can inject commands.',
 'Map the value to an environment variable in `env:` and read it as a quoted shell variable.',
 'azure-pipelines','''
macro := `\\$\\((Build\\.(SourceBranch|SourceBranchName|SourceVersionMessage|RequestedFor|RequestedForEmail)|System\\.PullRequest\\.(SourceBranch|SourceBranchName|TargetBranch|TargetBranchName))\\)`

deny contains res if {
	some s in input.ci_scripts
	regex.match(macro, s.text)
	res := {
		"msg": "the script expands a user-controlled macro",
		"path": s.at,
	}
}
''',
'''
trigger: [main]
steps:
  - script: echo "branch is $(Build.SourceBranchName)"
''',
'''
trigger: [main]
steps:
  - script: echo "branch is $BRANCH"
    env:
      BRANCH: $(Build.SourceBranchName)
''')

rule('azure-container-privileged','iac.ci.azure-container-privileged','ci.azure_container_privileged','high',
 'Azure Pipelines container runs with extra privileges',
 'A container resource sets options such as `--privileged`, `--cap-add`, host namespaces or the Docker socket. Steps in the container can then control the agent host.',
 'Remove the options. Give the container only the access the steps need.',
 'azure-pipelines','''
deny contains res if {
	some i, c in input.resources.containers
	is_string(c.options)
	regex.match(`--privileged|--cap-add|--(pid|ipc|net|network)[= ]host|docker\\.sock`, c.options)
	res := {
		"msg": sprintf("container %s runs with extra privileges", [object.get(c, "container", "")]),
		"path": ["resources", "containers", i, "options"],
	}
}
''',
'''
trigger: [main]
resources:
  containers:
    - container: build
      image: ubuntu:22.04
      options: --privileged
steps:
  - script: echo hi
''',
'''
trigger: [main]
resources:
  containers:
    - container: build
      image: ubuntu:22.04
      options: --cpus 2
steps:
  - script: echo hi
''')

# ---------- CircleCI
rule('circleci-orb-unpinned','iac.ci.circleci-orb-unpinned','ci.circleci_orb_unpinned','medium',
 'CircleCI orb is not pinned to an exact version',
 'An orb is imported with `volatile`, a major or minor version only, or no version. Its commands can change without any change in this config.',
 'Pin the orb to an exact version, for example `circleci/node@5.1.0`.',
 'circleci','''
deny contains res if {
	some o in input.ci_images
	o.kind == "orb"
	not regex.match(`@\\d+\\.\\d+\\.\\d+([-+][0-9A-Za-z.-]+)?$`, o.ref)
	res := {
		"msg": sprintf("orb %s is not pinned to an exact version", [o.ref]),
		"path": o.at,
	}
}
''',
'''
version: 2.1
orbs:
  node: circleci/node@5
jobs:
  build:
    docker:
      - image: cimg/base:2024.01
    steps:
      - checkout
''',
'''
version: 2.1
orbs:
  node: circleci/node@5.1.0
jobs:
  build:
    docker:
      - image: cimg/base:2024.01
    steps:
      - checkout
''')

rule('circleci-script-injection','iac.ci.circleci-script-injection','ci.circleci_script_injection','high',
 'CircleCI command interpolates a user-controlled value',
 'A run command contains `<< pipeline.git.branch >>`, `<< pipeline.git.tag >>` or a trigger parameter. CircleCI pastes the value into the command before the shell starts, so a crafted branch name can inject commands.',
 'Read the value from an environment variable such as `$CIRCLE_BRANCH` and quote it.',
 'circleci','''
deny contains res if {
	some s in input.ci_scripts
	regex.match(`<<\\s*pipeline\\.(git\\.(branch|tag)|trigger_parameters\\.[^>\\s]*)\\s*>>`, s.text)
	res := {
		"msg": "the command interpolates a user-controlled value",
		"path": s.at,
	}
}
''',
'''
version: 2.1
jobs:
  build:
    docker:
      - image: cimg/base:2024.01
    steps:
      - run: echo "<< pipeline.git.branch >>"
''',
'''
version: 2.1
jobs:
  build:
    docker:
      - image: cimg/base:2024.01
    steps:
      - run:
          command: echo "$CIRCLE_BRANCH"
''')

# ---------- Bitbucket
rule('bitbucket-pipe-unpinned','iac.ci.bitbucket-pipe-unpinned','ci.bitbucket_pipe_unpinned','medium',
 'Bitbucket pipe is not pinned to an exact version',
 'A pipe has no version, or a moving one such as latest. Pipes are Docker images that run with the step secrets, so a changed pipe runs new code in your build.',
 'Pin the pipe to an exact version such as `atlassian/aws-s3-deploy:1.2.0`, or to a digest.',
 'bitbucket-pipelines','''
deny contains res if {
	some p in input.ci_images
	p.kind == "pipe"
	not contains(p.ref, "@sha256:")
	not regex.match(`:\\d+\\.\\d+\\.\\d+$`, p.ref)
	res := {
		"msg": sprintf("pipe %s is not pinned to an exact version", [p.ref]),
		"path": p.at,
	}
}
''',
'''
image: atlassian/default-image:4
pipelines:
  default:
    - step:
        script:
          - pipe: atlassian/aws-s3-deploy:latest
''',
'''
image: atlassian/default-image:4
pipelines:
  default:
    - step:
        script:
          - pipe: atlassian/aws-s3-deploy:1.2.0
''')

rule('bitbucket-script-eval-untrusted-var','iac.ci.bitbucket-script-eval-untrusted-var','ci.bitbucket_script_eval_untrusted_var','high',
 'Bitbucket script passes a user-controlled variable to a shell',
 'A script runs `eval` or `sh -c` with a branch or tag variable that a user controls. The value is run as shell code, so a crafted branch name can run commands in the step.',
 'Do not evaluate the value. Quote it as a plain argument, and check it against an allow list first if the script must branch on it.',
 'bitbucket-pipelines','''
runner := `(^|[\\s;&|(])eval\\b|\\b(sh|bash|zsh|dash)\\s+-c\\b`

untrusted := `\\$\\{?BITBUCKET_(BRANCH|TAG|PR_DESTINATION_BRANCH|BOOKMARK)\\b`

deny contains res if {
	some s in input.ci_scripts
	regex.match(runner, s.text)
	regex.match(untrusted, s.text)
	res := {
		"msg": "the script runs a user-controlled variable as shell code",
		"path": s.at,
	}
}
''',
'''
image: atlassian/default-image:4
pipelines:
  default:
    - step:
        script:
          - eval "make release-$BITBUCKET_BRANCH"
''',
'''
image: atlassian/default-image:4
pipelines:
  default:
    - step:
        script:
          - echo "building $BITBUCKET_BRANCH"
          - make release
''')
