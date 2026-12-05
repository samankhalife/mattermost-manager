# GitLab CI

The [pipeline configuration](../.gitlab-ci.yml) validates, tests, packages, and scans the application. It creates release metadata for tags but **does not deploy to production**.

## When a pipeline runs

GitLab creates pipelines for merge requests, the default branch, Git tags, and manually started web pipelines. An ordinary push to another branch does not create a branch pipeline. New commits can cancel superseded interruptible work. For merge requests, Go, frontend, Compose validation, and image build jobs use path filters; the exact set of jobs depends on the files changed. Manually triggering a pipeline does not by itself publish images.

| Stage | What it checks or produces |
| --- | --- |
| Validate | Go formatting and vet; frontend lint and TypeScript checks; rendering of the server Compose configuration. |
| Test | Shuffled Go unit tests with coverage, Go race tests, and the frontend Vitest suite. Unit and race jobs leave the integration database URLs unset or empty. |
| Integration | Separate disposable PostgreSQL 16 services for analytics, channels/migrations, workload recovery, and a fresh migration followed by schema verification. |
| Build | Six Linux binaries (`api`, `worker`, `ingester`, `processor`, `cli`, `schema-validate`) with SHA-256 checksums, and the production frontend bundle. |
| Package | Backend and frontend image builds; registry publication and a Compose smoke test for the default branch and tags. |
| Security | Go vulnerability checks, npm dependency audit, and Trivy filesystem scans. See the failure policy below. |
| Release | A GitLab Release and a `release-images.txt` artifact naming the two tagged images. |

Never point integration jobs at an existing development, staging, or production database. The analytics suite deliberately drops and recreates the `public` schema.

## Runner and registry requirements

Validation, tests, integration, builds, and scans can use a standard Docker executor without privileged mode. The configuration uses Go 1.25, Node.js 22, and PostgreSQL 16. Allow access to the required container registries, package registries, and scanner databases. Configure internal mirrors using `GOPROXY`, npm registry settings, or runner-level configuration when needed. Four CPUs and 8 GB RAM are a starting point for sizing a runner, not a pipeline requirement.

Container builds and the Compose smoke test use Docker 27 with a Docker-in-Docker service. Use a runner configured to support it. If replacing builds with a rootless builder, plan separately for the smoke test: it still needs a working Docker daemon and host networking. Isolate untrusted merge-request builds from privileged publishing runners. Protect the default branch, release tags, and publishing credentials in GitLab. The YAML does not enforce tag protection or assign protected runner tags.

Merge-request image jobs build without logging in to push. Default-branch and tag pipelines use GitLab's Container Registry credentials to publish:

```text
$CI_REGISTRY_IMAGE/backend:$CI_COMMIT_SHA
$CI_REGISTRY_IMAGE/frontend:$CI_COMMIT_SHA
```

A default-branch build also pushes the branch name as a moving alias. A tag build also pushes the Git tag (for example, `v1.2.3`). Select a specific release or commit for deployment; use an image digest if an immutable reference is required. No deployment credentials are needed in this pipeline.

## What the Compose smoke test covers

On the default branch and tags, `compose:smoke` generates ephemeral Ed25519 keys, pulls the two commit-tagged images, and starts the frontend and its dependencies (API and PostgreSQL). It sets `SIDE_EFFECT_FENCE=true` and `SHADOW_READS_ONLY=true`. It does **not** start the worker, ingester, or processor, seed an administrator, or connect to a real Mattermost server.

The job probes API readiness on port `8080`, Nginx health on `8082`, and `/api/health` through Nginx. On failure, inspect the `compose-ps.txt` and `compose.log` artifacts. The job attempts to collect them and remove its disposable containers and volumes even after a failure. Generated keys and environment files are not listed as artifacts.

## Failure policy and reports

- Go format, unit tests, race tests, TypeScript checks, frontend tests, and production builds are blocking. `go:vet` and `frontend:lint` allow failures while existing findings are addressed; check their logs even when the pipeline passes.
- `security:govulncheck` is blocking. `security:trivy` fails on high or critical secret or misconfiguration findings. The separate `security:trivy-vulnerabilities` scan reports high and critical dependency vulnerabilities with available fixes without blocking the pipeline.
- `security:npm-audit` produces an advisory JSON report. It does not apply updates or run `npm audit fix --force`. GitLab edition-specific SAST and Secret Detection templates are not included by default.
- Coverage reports, binaries, the frontend bundle, and Compose diagnostics are retained for seven days. The npm audit and Trivy vulnerability JSON reports are retained for fourteen days.

## Run common checks locally

From the repository root:

```sh
go test -count=1 -shuffle=on ./...
go test -count=1 -shuffle=on -race ./...
go vet ./...
npm ci --prefix frontend
npm --prefix frontend run lint
npm --prefix frontend run typecheck
npm --prefix frontend run test
npm --prefix frontend run build
docker compose --env-file .env.docker.example config --quiet
```

The last command checks Compose syntax without starting containers. For a live installation with real keys and credentials, use the [Docker operations guide](DOCKER.md).
