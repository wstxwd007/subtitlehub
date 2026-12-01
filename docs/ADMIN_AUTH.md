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

The login cookie is HttpOnly and SameSite=Strict. The HTTPS/proxy Secure-cookie decision and CSRF/Origin/Host enforcement are completed in Module B.
