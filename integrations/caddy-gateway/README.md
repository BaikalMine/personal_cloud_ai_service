# Caddy HTTPS for AI Gateway

This standalone Docker Desktop project serves only `ai.neurodock.ru` and sends
requests to the public Gateway listener on `host.docker.internal:8090`, never
to the separate admin listener on `8091`. It rejects private service endpoints
before proxying. The base Compose file publishes no ports and the `cutover`
profile is off by default. The Windows overlay only publishes TCP 8443 on
`192.168.1.86`. The default issuer is a private Caddy CA, not public ACME.

## Offline validation

From this directory in PowerShell, after pulling the pinned official image:

```powershell
docker compose --profile cutover config --quiet
$image = docker compose --profile cutover config --images
$caddyfile = (Resolve-Path -LiteralPath ./Caddyfile).Path
docker run --rm --pull=never --network none --mount "type=bind,source=$caddyfile,target=/etc/caddy/Caddyfile,readonly" $image caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
```

## Start the Windows probe

From this directory, run `./firewall.ps1 -Action Add` in an administrator
PowerShell. It allows only inbound TCP 8443 on `192.168.1.86`; the remote
address is unrestricted because Keenetic may preserve the external client IP.

Then in a regular PowerShell:

```powershell
docker compose -f compose.yml -f compose.windows.yml --profile cutover up -d caddy
```

The probe CA used for route checks is `/data/caddy/pki/authorities/local/root.crt`
inside the container. Pass it explicitly to the test client; do not install it
in the host trust store or use a TLS bypass.

## Cutover and rollback

- Confirm other services do not depend on Keenetic's public TCP/443. Forward
  that port to `192.168.1.86:8443` without terminating TLS on the router. Verify
  the probe certificate from outside the LAN before enabling public ACME.
- After the route is confirmed, run the production command below. It recreates
  only Caddy and keeps both volumes. Use the same overlays for future Compose
  runs; the Windows overlay alone selects the probe CA. TLS-ALPN-01 requires
  public TCP/443, not TCP/80. Verify `/login`, trust, and expiry externally.
- Gateway client IP attribution may differ behind Docker Desktop. Do not widen
  trusted proxies to a whole shared Docker or LAN range to make forwarding work.
- To roll back, restore the previous route on Keenetic, then on Windows run
  `docker compose -f compose.yml -f compose.windows.yml --profile cutover rm -sf caddy`
  and `./firewall.ps1 -Action Remove` (administrator). Do not delete the volumes.

```powershell
docker compose -f compose.yml -f compose.windows.yml -f compose.production.yml --profile cutover up -d caddy
```
