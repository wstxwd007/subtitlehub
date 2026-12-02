# Administrator access

The first administrator is created only through a local interactive command. The HTTP API never permits an unauthenticated caller to claim the administrator account.

Run the command against the running container using the same numeric UID/GID configured by `PUID` and `PGID` (defaults: `1000:1000`). This keeps the credential file readable by the service process:

```sh
docker exec -it --user 1000:1000 <container-name> /usr/local/bin/subtitlehub admin init
```

If the container uses different `PUID`/`PGID` values, replace `1000:1000` with those exact values. If the service intentionally runs as root, use `--user 0:0`.

To recover a lost administrator password, use the same local terminal procedure with `admin reset-password`:

```sh
docker exec -it --user 1000:1000 <container-name> /usr/local/bin/subtitlehub admin reset-password
```

Passwords are read without terminal echo and are not accepted as command-line arguments or environment variables. The command writes `/data/admin-auth.json` atomically with mode `0600`. Password changes and local resets revoke existing sessions. Sessions are process-local and expire on service restart.

If the authentication state exists but is unreadable or corrupt, the service refuses to start. Do not delete the file to bypass authentication; restore it from a trusted backup or use a separately validated recovery procedure.

The login cookie is HttpOnly and SameSite=Strict. The Secure-cookie decision follows direct TLS or explicitly trusted proxy metadata. CSRF, Origin, Host and trusted-proxy checks are enforced by the HTTP middleware.

## HTTP and reverse-proxy boundary

Direct NAS/LAN HTTP remains supported by default for private IPs, loopback, single-label LAN hostnames, and `.local`/`.lan`/`.home` names. Public DNS names must be explicitly listed:

```text
SUBTITLEHUB_ALLOWED_HOSTS=subtitle.example.com,nas.lan,192.168.1.20
```

A reverse proxy is trusted only when its source IP/CIDR is explicitly configured:

```text
SUBTITLEHUB_TRUSTED_PROXIES=172.18.0.10/32,127.0.0.1
SUBTITLEHUB_ALLOWED_HOSTS=subtitle.example.com
```

Only those trusted peers may supply `X-Forwarded-Host` and `X-Forwarded-Proto`; all such headers from other peers are ignored. Do not list the entire LAN as trusted unless every device on that network is an administrative proxy. The proxy must overwrite forwarded headers and pass a single canonical host and scheme.

Set `SUBTITLEHUB_FORCE_HTTPS=true` only when HTTPS is available at the service or trusted proxy. It redirects safe browser requests and rejects insecure state-changing requests. Leave it unset for direct home-NAS HTTP access.

All state-changing `/api/*` requests require a same-origin `Origin` and an authenticated session with its synchronizer CSRF token in `X-CSRF-Token`. Browser requests receive the token from the authenticated status/login response. Untrusted `X-Forwarded-*` headers never enable HTTPS cookies or alter the allowed host.
