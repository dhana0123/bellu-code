"""Dockerfile rules, written from Docker's build best-practice documentation
and the CIS Docker Benchmark image section. Original text and fixtures."""
from lib import write_rule

BASE = "FROM alpine:3.19\n"


def d(slug, sev, title, why, fix, body, fail, ok):
    write_rule("dockerfile", slug, f"iac.docker.{slug}", title, sev, f"{title}. {why}", fix, ["dockerfile"], body, fail, ok, "dockerfile")


def cmd_re(slug, sev, title, why, fix, cmd, pattern, fail_line, ok_line, unless=None):
    extra = f"\tnot regex.match(`{unless}`, line)\n" if unless else ""
    body = f'''
deny contains res if {{
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "{cmd}"
	line := concat(" ", c.value)
	regex.match(`{pattern}`, line)
{extra}	res := {{
		"msg": "{title}",
		"path": ["stages", si, "commands", ci],
	}}
}}
'''
    d(slug, sev, title, why, fix, body, BASE + fail_line + "\n", BASE + ok_line + "\n")


SECRET_NAME = r"(?i)(password|passwd|secret|token|api_?key|private_?key)"


def run():
    d("user-root-final-stage", "high", "Image runs as root", "A compromise of the process gives root inside the container.",
      "Add a USER instruction with an unprivileged user before CMD.", '''
last_user(st) := u if {
	users := [x | some c in st.commands; c.cmd == "USER"; x := lower(split(c.value[0], ":")[0])]
	count(users) > 0
	u := users[count(users) - 1]
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	not last_user(st)
	res := {"msg": "the final stage sets no USER", "path": ["stages", n - 1]}
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	last_user(st) in {"root", "0"}
	res := {"msg": "the final stage ends as root", "path": ["stages", n - 1]}
}
''', BASE + 'CMD ["/bin/app"]\n', BASE + 'USER app\nCMD ["/bin/app"]\n')
    d("base-image-latest-tag", "medium", "Base image is untagged or uses latest", "The build is not reproducible and can pull in breaking or unreviewed changes.",
      "Pin the base image to a version tag or digest.", '''
stage_names := {n | some s in input.stages; n := s.name; is_string(n)}

floating(img) if not regex.match(`:[^/:]+$`, img)

floating(img) if endswith(img, ":latest")

deny contains res if {
	some si, st in input.stages
	img := st.from
	img != "scratch"
	not contains(img, "$")
	not contains(img, "@")
	not img in stage_names
	floating(img)
	res := {"msg": sprintf("base image %s is not pinned", [img]), "path": ["stages", si]}
}
''', "FROM alpine\nUSER app\n", "FROM alpine:3.19\nUSER app\n")
    d("add-instead-of-copy", "low", "ADD is used for plain files", "ADD has extra behavior (archives and URLs) that is easy to trigger by accident.",
      "Use COPY unless you need archive extraction.", '''
archive(src) if regex.match(`(?i)\\.(tar|tgz|tar\\.gz|tar\\.bz2|tar\\.xz|zip)$`, src)

remote(src) if regex.match(`^https?://`, src)

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ADD"
	count(c.value) > 1
	some i, src in c.value
	i < count(c.value) - 1
	not archive(src)
	not remote(src)
	res := {"msg": "ADD used for a plain file", "path": ["stages", si, "commands", ci]}
}
''', BASE + "ADD app.conf /etc/app.conf\n", BASE + "COPY app.conf /etc/app.conf\n")
    d("add-remote-url", "medium", "ADD downloads from a URL", "The download is not verified and is cached by URL.",
      "Download with curl or wget and verify a checksum, or COPY a local file.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "ADD"
	some src in c.value
	regex.match(`^https?://`, src)
	res := {"msg": "ADD downloads from a URL", "path": ["stages", si, "commands", ci]}
}
''', BASE + "ADD https://example.com/app.tar.gz /opt/\n", BASE + "COPY app.tar.gz /opt/\n")
    d("no-healthcheck", "low", "Image defines no HEALTHCHECK", "The runtime cannot tell a hung service from a healthy one.",
      "Add a HEALTHCHECK instruction to the final stage.", '''
has_health(st) if {
	some c in st.commands
	c.cmd == "HEALTHCHECK"
	c.value[0] != "NONE"
}

deny contains res if {
	n := count(input.stages)
	n > 0
	st := input.stages[n - 1]
	not has_health(st)
	res := {"msg": "the final stage has no HEALTHCHECK", "path": ["stages", n - 1]}
}
''', BASE + 'CMD ["/bin/app"]\n', BASE + 'HEALTHCHECK CMD wget -q -O /dev/null http://localhost/ || exit 1\nCMD ["/bin/app"]\n')
    cmd_re("curl-pipe-shell", "high", "Script is piped from the network into a shell", "The script is run without any integrity check.",
           "Download the file, verify its checksum, then run it.", "RUN", r"(curl|wget)[^|;&]*\|\s*(sudo\s+)?(ba|z|da)?sh\b",
           "RUN curl -fsSL https://example.com/install.sh | sh", "RUN curl -fsSL -o /tmp/install.sh https://example.com/install.sh")
    d("expose-ssh-port", "medium", "Image exposes the SSH port", "An SSH daemon in a container adds an extra login path.",
      "Remove EXPOSE 22 and use the runtime's exec facility.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "EXPOSE"
	some p in c.value
	regex.match(`^22(/(tcp|udp))?$`, p)
	res := {"msg": "port 22 is exposed", "path": ["stages", si, "commands", ci]}
}
''', BASE + "EXPOSE 22\n", BASE + "EXPOSE 8080\n")
    cmd_re("sudo-in-run", "medium", "RUN uses sudo", "Build steps already run as the build user; sudo hides privilege changes.",
           "Switch user with USER instead of sudo.", "RUN", r"(^|[;&|(]\s*|\s)sudo\s",
           "RUN sudo apk add curl", "RUN apk add --no-cache curl")
    cmd_re("env-holds-secret", "high", "ENV sets a secret value", "The value stays in the image layers and in docker inspect.",
           "Pass secrets at run time or use BuildKit secret mounts.", "ENV",
           SECRET_NAME.replace("(?i)", "(?i)(^|\\s)[a-z0-9_]*") + r"[a-z0-9_]*(=|\s+)[^$\s]\S*",
           "ENV DB_PASSWORD=hunter2", "ENV APP_MODE=production")
    cmd_re("arg-holds-secret", "medium", "ARG carries a secret", "Build arguments are stored in the image history.",
           "Use BuildKit secret mounts.", "ARG", SECRET_NAME.replace("(?i)", "(?i)^[a-z0-9_]*") + r"[a-z0-9_]*(=.*)?$",
           "ARG NPM_TOKEN", "ARG APP_VERSION")
    cmd_re("chmod-world-writable", "medium", "File mode is set to world-writable", "Any user in the container can change the file.",
           "Use the narrowest mode that works, such as 755 or 644.", "RUN", r"chmod\s+(-[a-zA-Z]+\s+)*(0?777|a\+rwx|ugo\+rwx|o\+w)\b",
           "RUN chmod -R 777 /app", "RUN chmod -R 755 /app")
    cmd_re("setuid-bit-set", "medium", "RUN sets the setuid bit", "A setuid binary can raise privileges inside the container.",
           "Do not set setuid or setgid bits.", "RUN", r"chmod\s+(-[a-zA-Z]+\s+)*([ug]\+s|[2-7][0-7]{3})\b",
           "RUN chmod u+s /usr/bin/tool", "RUN chmod 755 /usr/bin/tool")
    cmd_re("apk-add-without-no-cache", "low", "apk add keeps the package index", "The index stays in the layer and grows the image.",
           "Use apk add --no-cache.", "RUN", r"apk\s+(-[-a-z]+\s+)*add\b", "RUN apk add curl", "RUN apk add --no-cache curl",
           unless=r"--no-cache|/var/cache/apk")
    cmd_re("apt-install-with-recommends", "low", "apt-get install pulls in recommended packages", "Extra packages grow the image and the attack surface.",
           "Use apt-get install --no-install-recommends.", "RUN", r"apt(-get)?\s+(-[-a-z]+\s+)*install\b",
           "RUN apt-get install -y curl", "RUN apt-get install -y --no-install-recommends curl", unless=r"--no-install-recommends")
    cmd_re("apt-update-without-install", "medium", "apt-get update runs alone in a layer", "The cached index goes stale and later installs use old data.",
           "Run update and install in the same RUN.", "RUN", r"apt(-get)?\s+update\b", "RUN apt-get update",
           "RUN apt-get update && apt-get install -y --no-install-recommends curl", unless=r"\binstall\b")
    cmd_re("apt-upgrade-in-build", "low", "Build upgrades all packages", "The result depends on the day of the build.",
           "Pin the base image and install only what you need.", "RUN", r"apt(-get)?\s+(-[-a-z]+\s+)*(dist-)?upgrade\b",
           "RUN apt-get upgrade -y", "RUN apt-get install -y --no-install-recommends curl")
    cmd_re("yum-install-without-clean", "low", "yum install keeps its cache", "The cache stays in the layer and grows the image.",
           "Run yum clean all in the same RUN.", "RUN", r"(yum|dnf)\s+(-[-a-z]+\s+)*install\b",
           "RUN yum install -y curl", "RUN yum install -y curl && yum clean all", unless=r"(yum|dnf)\s+clean\s+all")
    cmd_re("pip-install-keeps-cache", "low", "pip install keeps its cache", "The cache stays in the layer and grows the image.",
           "Use pip install --no-cache-dir.", "RUN", r"pip3?\s+(-[-a-z]+\s+)*install\b",
           "RUN pip install flask", "RUN pip install --no-cache-dir flask", unless=r"--no-cache-dir")
    d("workdir-relative-path", "low", "WORKDIR uses a relative path", "The directory depends on earlier instructions and is easy to get wrong.",
      "Use an absolute path.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "WORKDIR"
	p := c.value[0]
	not startswith(p, "/")
	not startswith(p, "$")
	not regex.match(`^[A-Za-z]:`, p)
	res := {"msg": "WORKDIR is relative", "path": ["stages", si, "commands", ci]}
}
''', BASE + "WORKDIR app\n", BASE + "WORKDIR /app\n")
    for cmd, slug in [("CMD", "multiple-cmd"), ("ENTRYPOINT", "multiple-entrypoint")]:
        d(slug, "low", f"Stage has more than one {cmd}", f"Only the last {cmd} takes effect; earlier ones are dead and confusing.",
          f"Keep one {cmd} per stage.", f'''
deny contains res if {{
	some si, st in input.stages
	cmds := [i | some i, c in st.commands; c.cmd == "{cmd}"]
	count(cmds) > 1
	res := {{"msg": "more than one {cmd}", "path": ["stages", si, "commands", cmds[1]]}}
}}
''', BASE + f'{cmd} ["a"]\n{cmd} ["b"]\n', BASE + f'{cmd} ["a"]\n')
    d("maintainer-deprecated", "info", "MAINTAINER instruction is used", "MAINTAINER is deprecated.",
      "Use a LABEL org.opencontainers.image.authors instead.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "MAINTAINER"
	res := {"msg": "MAINTAINER is deprecated", "path": ["stages", si, "commands", ci]}
}
''', BASE + "MAINTAINER dev@example.com\n", BASE + 'LABEL org.opencontainers.image.authors="dev@example.com"\n')
    cmd_re("cd-instead-of-workdir", "low", "RUN changes directory with cd", "The directory change is lost after the RUN and is hard to follow.",
           "Use WORKDIR.", "RUN", r"^\s*cd\s", "RUN cd /app", "RUN make -C /app")
    cmd_re("tls-verification-disabled", "high", "Download or install skips TLS verification", "A network attacker can replace the content.",
           "Remove the option that disables certificate checks.", "RUN",
           r"curl\s[^|;&]*(-k\b|--insecure)|wget\s[^|;&]*--no-check-certificate|strict-ssl\s+false|--trusted-host|NODE_TLS_REJECT_UNAUTHORIZED=0|GIT_SSL_NO_VERIFY",
           "RUN curl -k https://example.com/a -o /a", "RUN curl https://example.com/a -o /a")
    d("copies-private-key", "high", "A private key file is copied into the image", "Anyone with the image can read the key.",
      "Use BuildKit secret mounts or mount keys at run time.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd in {"COPY", "ADD"}
	some i, src in c.value
	i < count(c.value) - 1
	regex.match(`(^|/)(id_rsa|id_dsa|id_ecdsa|id_ed25519)$|\\.(pem|key|p12|pfx)$`, src)
	res := {"msg": "a private key file is copied", "path": ["stages", si, "commands", ci]}
}
''', BASE + "COPY id_rsa /root/.ssh/id_rsa\n", BASE + "COPY app.conf /etc/app.conf\n")
    cmd_re("credentials-in-url", "high", "A URL in RUN carries credentials", "The credentials stay in the image history.",
           "Use BuildKit secret mounts or a credential helper.", "RUN", r"https?://[^/\s:@]+:[^/\s@]+@",
           "RUN git clone https://user:pass@example.com/r.git", "RUN git clone https://example.com/r.git")
    d("docker-socket-volume", "high", "VOLUME exposes the Docker socket", "Access to the socket is root access on the host.",
      "Do not mount the Docker socket into containers.", '''
deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd == "VOLUME"
	some v in c.value
	contains(v, "docker.sock")
	res := {"msg": "VOLUME names the Docker socket", "path": ["stages", si, "commands", ci]}
}
''', BASE + "VOLUME /var/run/docker.sock\n", BASE + "VOLUME /data\n")
    d("copy-whole-build-context", "low", "COPY or ADD copies the whole build context", "Secrets, VCS data and build outputs end up in the image.",
      "Copy only the files the image needs, and use a .dockerignore file.", '''
from_other_stage(c) if {
	some f in c.flags
	startswith(f, "--from")
}

deny contains res if {
	some si, st in input.stages
	some ci, c in st.commands
	c.cmd in {"COPY", "ADD"}
	not from_other_stage(c)
	count(c.value) == 2
	c.value[0] in {".", "./", "*"}
	res := {"msg": "the whole build context is copied", "path": ["stages", si, "commands", ci]}
}
''', BASE + "COPY . /app\n", BASE + "COPY src/ /app/src/\n")
