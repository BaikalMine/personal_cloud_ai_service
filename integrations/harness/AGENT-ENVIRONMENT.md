# Managed Harness Environment

This overlay upgrades only Harness. It does not change GPU admission, mining policy,
model retention, model weights, context budgets, or other service runtimes.

## Agent Tools

- Python 3 and pip, with a persistent virtual environment at `/workspace/.venv`.
- GCC/G++, make, CMake, Ninja, Python headers, libffi/OpenSSL headers.
- Existing Bash, Git, curl, ripgrep, Node.js, Java, Ghidra and REA are preserved.
- Public HTTP/HTTPS repositories are accessible through a dedicated egress proxy.
- The agent receives environment facts through Harness's runtime-context registry.
- The workspace and installed Python dependencies survive container recreation.

The root filesystem remains read-only. Package installation does not require root
or changing the host. Python packages use `python3 -m pip install PACKAGE`.
Git uses HTTPS, not SSH. Direct DNS, ping and arbitrary outbound TCP are not exposed.
This is a Linux agent environment, not direct Windows desktop/host control.

## Network Boundary

Harness remains attached only to its existing internal Docker network. A separate
non-root Squid proxy has the public network route, with no published ports, host
mounts or credentials. It allows public HTTP port 80 and HTTPS CONNECT port 443.
Loopback, private/reserved addresses, metadata services, Docker-host aliases and
internal service names are denied. Destination address checks apply to DNS names
as well as IP literals. Browsing access logs and response caching are disabled.

The existing Harness launcher installs its own HTTP proxy policy from the standard
environment variables. Internal model traffic bypasses the proxy via `NO_PROXY`.
Custom HTTP clients must honor `HTTP_PROXY`/`HTTPS_PROXY`; Node child processes
receive the launcher's normalized proxy policy.

## Deployment

Build `agent-environment.Dockerfile` on the exact Q6 production baseline and
`egress/Dockerfile` for the separate proxy. `scripts/deploy-harness-environment.ps1`
pins both tested image IDs, refuses active Harness/GPU work, backs up the production
override, changes only Harness plus its egress service, and rolls back on failed
readiness/network checks. It never cancels user tasks or changes mining itself.
It preserves existing sessions, attachments, profiles and workspace contents.

## References

- [Python virtual environments](https://docs.python.org/3/library/venv.html)
- [Squid access rules](https://www.squid-cache.org/Doc/config/http_access/)
- [Squid ACL configuration](https://www.squid-cache.org/Doc/config/acl/)
