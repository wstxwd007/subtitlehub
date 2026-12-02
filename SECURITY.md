# Security Policy

## Supported versions

Security fixes should target the latest maintained source on the default branch and the latest published SubtitleHub release. The current development target is **v0.2.25 Candidate**; it has not been formally released. Older releases may not receive security fixes; upgrade only after reviewing the release notes and backing up persistent data.

## Current security posture

SubtitleHub is designed for self-hosted use on a trusted home/NAS network. The following protections are documented in the current implementation:

- Media operations are constrained to configured media roots and validated against real paths; sensitive operations re-check the current media/index relationship.
- Symlink and ordinary-file checks are used for subtitle deletion and other constrained file operations.
- Subtitle upload, archive extraction, provider responses and command output have explicit size/count/time bounds.
- Downloads are written through temporary files and atomic rename after validation.
- Provider credentials are encrypted before SQLite persistence with AES-256-GCM. Each envelope carries a format version and key ID; provider ID and field name are authenticated as AAD. The 256-bit keyring is stored separately at `/data/provider-keys.json` with restrictive file permissions.
- The administration config API omits direct Provider secret values and reports whether each credential is configured. Proxy and Provider endpoint URL userinfo, sensitive query values and fragments are redacted from the returned configuration; saving an unchanged redacted URL preserves its original stored value. These responses are additionally protected by the administrator session and request-security middleware.
- SQLite databases, WAL files and normal backups contain encrypted Provider and proxy credential envelopes. The keyring is sensitive and must be backed up separately through a protected channel. Pre-encryption migration backups may contain plaintext credentials and must be treated as highly sensitive.
- Provider errors, circuit diagnostics and UI diagnostic messages apply credential redaction. Continue treating logs and diagnostic exports as sensitive and review new error paths before release.
- Provider failures, rate limits and cooldowns are isolated rather than bypassed.

These controls reduce risk but do not constitute a formal security certification or guarantee that every deployment is safe. Treat pre-encryption migration backups and the separate keyring as highly sensitive; normal post-migration SQLite data contains authenticated ciphertext for Provider and proxy credentials.

## Important deployment limitation

**The administration UI and API require the locally initialized administrator session.** First-time initialization requires either the short-lived private startup-log setup code or a local interactive CLI. Password recovery remains CLI-only. The setup code is an intentional, limited exception to ordinary secret-free logging; restrict access to startup logs and set `SUBTITLEHUB_WEB_SETUP=false` when logs cannot be kept private. Keep the service on a trusted network and use HTTPS for remote access; a trusted reverse proxy must be explicitly configured and must overwrite forwarded headers.

## Reporting a vulnerability

Please do not publish exploit details, credentials, private media paths, database files, or unredacted logs in a public issue.

Report suspected vulnerabilities privately to the repository maintainer. If GitHub's private vulnerability reporting is enabled for this repository, use the repository **Security** tab to submit a private report. Otherwise, contact the maintainer through an established private channel before public disclosure. Include:

- affected release/commit and deployment context;
- concise impact and prerequisites;
- reproducible steps or a minimal proof of concept;
- sanitized logs, without credentials, cookies, tokens, media names or private URLs;
- any suggested mitigation.

Allow reasonable time for triage and a coordinated fix before public disclosure. Do not test against systems or media libraries you do not own or have permission to assess.

## Security review checklist for changes

- Validate all user-controlled paths against configured roots after resolving symlinks.
- Bound request bodies, archive entries, extracted bytes, subprocess output and execution time.
- Avoid logging Authorization, Cookie, passwords, JWTs, API keys and temporary provider URLs; verify redaction on every error and diagnostic path.
- Preserve provider rate limits, cooldowns and anti-bot/verification boundaries.
- Review SSRF, path traversal, symlink races, archive traversal, resource exhaustion, SQL handling and unsafe subprocess invocation when relevant.
- Keep dependencies and GitHub Actions under review; scope CI permissions to the minimum needed.
- Never commit secrets, production database files, personal media paths or unredacted diagnostic exports.

See [docs/PROJECT_STATUS.md](docs/PROJECT_STATUS.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the documented application boundaries.
