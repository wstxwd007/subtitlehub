# Administrator access

## First-time setup (Portainer / Docker)

When no administrator credential file exists, the service issues a random 192-bit, 48-character hexadecimal setup code once at startup. Open the container's private Logs view and find the latest `SUBTITLEHUB_SETUP_CODE=` line. Enter only the 48 characters after the equals sign in the web setup form, choose a password (at least 12 characters and at most 1024 UTF-8 bytes), and confirm it. Successful setup returns to the normal login form; it does not issue a session automatically.

The code is valid for 30 minutes and is disabled after 10 incorrect code attempts across all clients. Restart the container locally to generate a replacement if needed; previous codes immediately become invalid. No HTTP endpoint generates or reveals the code. The runtime retains only its SHA-256 digest. The initial credential is created exclusively with mode `0600`, so concurrent HTTP requests and a separate CLI initialization cannot overwrite the first credential. Existing administrator accounts never enter web setup.

Treat container startup logs as sensitive: the short-lived bootstrap capability is deliberately printed once to the local operator console, even if informational logging is disabled. Do not share or forward these logs to untrusted systems. Set `SUBTITLEHUB_WEB_SETUP=false` before starting the container if private log access is not assured, or if CLI-only initialization is preferred. Use trusted LAN HTTP or HTTPS; do not expose an uninitialized instance to the public Internet. If storage or credential state is invalid, use local recovery; never delete production credential files merely to reopen setup.

## Local CLI fallback and recovery

The local interactive command remains supported.

Run the command against the running container using the same numeric UID/GID configured by `PUID` and `PGID` (defaults: `1000:1000`). This keeps the credential file readable by the service process:

```sh
docker exec -it --user 1000:1000 <container-name> /usr/local/bin/subtitlehub admin init
```

If the container uses different `PUID`/`PGID` values, replace `1000:1000` with those exact values. If the service intentionally runs as root, use `--user 0:0`.

To recover a lost administrator password, use the same local terminal procedure with `admin reset-password`:

```sh
docker exec -it --user 1000:1000 <container-name> /usr/local/bin/subtitlehub admin reset-password
```

Restart the service after CLI initialization or reset so the running process reloads credentials and revokes its sessions. Passwords are read without terminal echo and are not accepted as command-line arguments or environment variables. The command writes `/data/admin-auth.json` atomically with mode `0600`. Password changes and local resets revoke existing sessions. Sessions are process-local and expire on service restart.

If the authentication state exists but is unreadable or corrupt, the service refuses to start. Do not delete the file to bypass authentication; restore it from a trusted backup or use a separately validated recovery procedure.

The login cookie is HttpOnly and SameSite=Strict. The Secure-cookie decision follows direct TLS or explicitly trusted proxy metadata. CSRF, Origin, Host and trusted-proxy checks are enforced by the HTTP middleware.

## Change an existing password

In Service Settings → Account and Security, enter the current password, new password, and new password confirmation. All fields are masked. The server requires the current password in addition to the session, Origin and CSRF checks. A separate account-wide limit allows five admitted verification attempts per 15-minute window, independent of client IP or session. On success all sessions are revoked and a new login is required. Local CLI recovery remains available if the current password is lost. Existing credential files need no migration.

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

All state-changing `/api/*` requests require a same-origin `Origin`. Login and first-time setup are the only pre-session authentication mutations; setup additionally requires the active private code and is disabled once credentials exist. Other mutations require an authenticated session with its synchronizer CSRF token in `X-CSRF-Token`. Browser requests receive the token from the authenticated status/login response. Untrusted `X-Forwarded-*` headers never enable HTTPS cookies or alter the allowed host.
