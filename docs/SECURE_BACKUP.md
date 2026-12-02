# Encrypted database backup and recovery

Provider credentials are AES-256-GCM encrypted before being written to SQLite. The keyring is stored independently at `/data/provider-keys.json`; it is not embedded in the database or ordinary backup manifest.

## Create a consistent backup

Run this inside the container while the application is running:

```sh
docker exec <container-name> /usr/local/bin/subtitlehub admin backup --destination /data/backups/subtitlehub-YYYYMMDD-HHMMSS.db
```

The backup uses SQLite's Online Backup API, so committed WAL transactions are included without copying a live database file. The database and its `.manifest.json` sidecar are created with mode `0600`. The manifest contains the state format and required key IDs only; it never contains key bytes.

Keep `/data/provider-keys.json` in a separate, access-restricted backup location. It contains the master key material. Do not upload it to a public repository, include it in ordinary logs, or store it beside an untrusted copy of the database. If the keyring is lost, encrypted credentials cannot be recovered.

A pre-encryption migration backup may contain plaintext Provider credentials. Its manifest explicitly sets `plaintext_credentials: true`; protect it accordingly.

## Restore

Stop the container first. The restore command also acquires the database process lock and refuses to proceed if another SubtitleHub process owns the database.

Restore the keyring file to `/data/provider-keys.json` first, preserving restrictive permissions, then run:

```sh
docker exec <container-name> /usr/local/bin/subtitlehub admin restore --backup /data/backups/subtitlehub-YYYYMMDD-HHMMSS.db
```

The command validates the manifest's required key versions, SQLite integrity, application state version and file permissions. It stages a complete replacement database and atomically renames it into place. Restart the container only after the command succeeds.

Do not restore only the main SQLite file while the application is running. Do not delete `/data` as a recovery step. For rollback to v0.2.24, restore a pre-encryption database backup before starting the older image; v0.2.24 cannot read AES-GCM credential envelopes. Preserve the matching keyring state separately.
