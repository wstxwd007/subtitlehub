# SubtitleHub GitHub Governance Phase 1 Report

- Execution date: 2026-11-30
- Repository: [wstxwd007/subtitlehub](https://github.com/wstxwd007/subtitlehub)
- Base branch / SHA: `main` / `1a37d5cb19c0561f8944649ec53b019e0091c830`
- Work branch: `docs/project-governance-phase1`
- Pull request: [#16 — docs: establish Phase 1 project governance](https://github.com/wstxwd007/subtitlehub/pull/16)
- Reviewed PR commit: `a712569e2bb1c2b5190258e2b7e4b7b19dae754d`
- PR state at the reviewed commit: Open, not merged.

> The SHA above identifies the commit whose Phase 1 contents were reviewed. This report intentionally does not attempt to record the final commit SHA that contains this report itself; the PR and GitHub commit history are authoritative for that value.

## 1. Actual changes

Exactly five documentation files were added:

| File | Contents |
| --- | --- |
| `AGENTS.md` | Developer/agent workflow, compatibility, security and quality-gate rules |
| `SECURITY.md` | Security posture, Provider credential exposure/storage risks and vulnerability reporting |
| `SubtitleHub-GitHub-Governance-Phase1-Report.md` | This execution report and evidence summary |
| `docs/PROJECT_STATUS.md` | v0.2.24 baseline, architecture, capabilities, risks and Phase 1 acceptance state |
| `docs/ROADMAP.md` | Prioritized P0–P3 engineering roadmap |

All five are Markdown documentation files. No business source, application version, Dockerfile, Docker build script, Actions workflow, repository setting or production environment was changed. No image was built or published.

## 2. Scope and compatibility

- The Phase 1 change is documentation-only.
- Existing Docker Hub tags, multi-architecture build, OCI metadata, SBOM/provenance, manifest/version verification and smoke-test workflow were not modified.
- The Docker Hub workflow excludes Markdown and `docs/**` from main-push builds; this documentation-only merge is not expected to publish an image or update `latest`.
- CI has no corresponding Markdown path exclusion and is expected to run for the PR and the resulting main update.
- No production QNAP operation or data migration was performed.

## 3. GitHub Actions evidence

The reviewed commit `a712569e2bb1c2b5190258e2b7e4b7b19dae754d` was validated by [CI Run #51](https://github.com/wstxwd007/subtitlehub/actions/runs/46243992035):

- Workflow: `CI`; event: `pull_request`.
- Run status: `completed`; conclusion: `success`.
- Job `verify`: `completed / success`.
- Frontend: `npm ci`, `npm run check`, `npm test`, `npm run build`.
- Backend: `go test ./...`, `go test -race ./...`, `go vet ./...`.

Run #51's head SHA matched the reviewed PR commit exactly. The repository's `make verify` runs frontend install/check/test/build plus Go test and vet; it does **not** run Go Race Test. Race Test is a separate GitHub Actions CI step. No local `make verify` execution is claimed.

The documentation corrections made after the reviewed commit require their own latest-HEAD CI result before PR #16 is merged. That result is to be read from the PR's current head and Actions run, not inferred from Run #51.

## 4. Security disclosure

The current v0.2.24 implementation has no built-in administration authentication. The configuration API serializes Provider settings, including configured API keys, tokens, cookies and passwords; the configuration update response may also include those values. Provider credentials are persisted in the SQLite JSON state without application-layer encryption. The database, WAL and backups must therefore be treated as sensitive.

Some individual logging/error paths redact data, but comprehensive redaction across every Provider, task, API and diagnostic path has not been established. These are documented risks for v0.2.25 remediation, not claims that the current implementation is already protected.

## 5. Phase 1 acceptance

| Item | Result |
| --- | --- |
| Governance guide | Added |
| Security policy | Added, including Provider credential risks |
| Project status and roadmap | Added |
| Exact five-file inventory | Corrected |
| Reviewed commit SHA | Recorded without self-referential final SHA |
| `make verify` vs Race Test description | Corrected |
| CI for reviewed commit | Run #51 passed on exact reviewed SHA |
| CI for final corrected PR HEAD | Must be confirmed before merge |
| Business source / version / Docker workflow | Unchanged |
| Production QNAP / repository settings | Untouched |

Phase 1 is ready for final merge only after GitHub confirms the corrected PR HEAD has successful CI, remains based on current `main`, and has no merge conflict. The final merge commit SHA should be recorded in the project status or execution notes after merge, not pre-written into this self-referential report.
