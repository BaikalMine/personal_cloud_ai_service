# Harness Behind a Host-Rewriting Proxy

By default Harness accepts only the configured PublicURL and AdminURL Host.
If the public reverse proxy replaces Host with an internal address, configure
both `HARNESS_INGRESS_HOST` and `HARNESS_INGRESS_PEERS` on the Gateway app.

`HARNESS_INGRESS_HOST` is the exact internal Host, including its port when used.
`HARNESS_INGRESS_PEERS` is a list of the proxy's immediate socket IP addresses
or CIDRs, using the existing network-list configuration format. Prefer exact
addresses rather than a broad private subnet.

When the published Gateway port is reachable through several Docker bridge
networks, include every host-facing bridge gateway as an exact `/32` peer.
Container recreation can change which bridge receives host traffic. The
service-repair deployment script reads only the known backend/default network
gateways; it excludes the private Harness network and keeps the internal Host
check unchanged. Refresh these peers after changing Docker network topology.

Only requests matching BOTH values get a cloned request with the canonical
PublicURL Host. X-Forwarded-Host and X-Forwarded-For are never used to establish
this trust. Admin authentication, Origin/Fetch Metadata checks, path checks,
query-token rejection and upload limits remain enforced. This setting applies
only to Harness browser routes, not the rest of the Gateway.

Source-check diagnostics record a fixed reason code. Internal host/IP labels
are emitted only for valid local/private addresses; arbitrary host values,
cookies, query values, authorization, prompts and media are not logged.
