# Security Policy

## Supported versions

Security fixes should target the latest maintained source on the default branch and the latest published SubtitleHub release. The repository currently documents **v0.2.24**. Older releases may not receive security fixes; upgrade only after reviewing the release notes and backing up persistent data.

## Current security posture

SubtitleHub is designed for self-hosted use on a trusted home/NAS network. The following protections are documented in the current implementation:

- Media operations are constrained to configured media roots and validated against real paths; sensitive operations re-check the current media/index relationship.
- Symlink and ordinary-file checks are used for subtitle deletion and other constrained file operations.
- Subtitle upload, archive extraction, provider responses and command output have explicit size/count/time bounds.
- Downloads are written through temporary files and atomic rename after validation.
- Provider credentials are stored locally in the application SQLite state; logs and user-facing errors are intended to avoid exposing credentials and temporary download URLs.
- Provider failures, rate limits and cooldowns are isolated rather than bypassed.

These controls reduce risk but do not constitute a formal security certification or guarantee that every deployment is safe.

## Important deployment limitation

**The administration UI and API do not provide built-in user authentication by default.** Treat the service as trusted-LAN software. Do not expose its port directly to the public Internet. For remote access, use a properly maintained reverse proxy or access gateway that enforces authentication and HTTPS, and restrict network reachability. A reverse proxy does not change the application's own trust model.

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
- Avoid logging Authorization, Cookie, passwords, JWTs, API keys and temporary provider URLs.
- Preserve provider rate limits, cooldowns and anti-bot/verification boundaries.
- Review SSRF, path traversal, symlink races, archive traversal, resource exhaustion, SQL handling and unsafe subprocess invocation when relevant.
- Keep dependencies and GitHub Actions under review; scope CI permissions to the minimum needed.
- Never commit secrets, production database files, personal media paths or unredacted diagnostic exports.

See [docs/PROJECT_STATUS.md](docs/PROJECT_STATUS.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the documented application boundaries.
