# Running Mattermost Manager with Docker Compose

The [Compose stack](../docker-compose.yml) runs PostgreSQL 16, the Go API, three background services (`worker`, `ingester`, and `processor`), and an Nginx frontend on a single host. It connects to an existing Mattermost server. For a separate development instance of Mattermost, see the [project README](../README.md).

## First installation

From the repository root, with Docker Engine, Compose v2, Make, and an OpenSSL version that supports Ed25519 installed:

```sh
cp -n .env.docker.example .env.docker
chmod 600 .env.docker
make docker-secrets
```

The generator creates a private key at `secrets/jwt/private.pem` and a matching public key at `secrets/jwt/public/primary.pem`. It refuses to overwrite existing keys. Copy the printed `INTEGRATION_ENCRYPTION_KEY` and `WEBHOOK_SECRET` into `.env.docker`, replace all remaining `CHANGE_ME` values, and set `DB_PASSWORD`, `BOOTSTRAP_ADMIN_EMAIL`, and `BOOTSTRAP_ADMIN_PASSWORD` for this installation. Keep this file and the keys private and back them up separately from the database.

The backend runs as UID/GID `65532` and must be able to read the mounted key files. On Linux, owner-only permissions on files owned by your host account may prevent startup. Grant the mapped container user read access to the key files and traversal/read access to the public-key directory; do not make the private key world-readable.

```sh
make docker-config       # Validate the Compose configuration
make docker-up           # Build images, start PostgreSQL, migrate, and start services
make docker-bootstrap    # Seed the first administrator
```

`docker-up` runs the migration through the CLI before bringing up the application. To verify the schema explicitly, run `docker compose --env-file .env.docker run --rm --entrypoint /app/bin/cli api db verify`. Bootstrap is separate: run it once, not after every restart, because re-seeding updates the password for the supplied email.

## First login and network access

1. Open `http://SERVER_IP:8082` and sign in with the bootstrap credentials.
2. In the Mattermost settings panel, enter the server URL, API token, request timeout, and retry count. Activate the configuration. The services read it from the database; no separate Mattermost connection environment variable is needed.
3. Use a URL reachable from the backend containers. A URL that works in your browser may not work in a container: `localhost` there means the container itself.

| Service | Default access | Deployment notes |
| --- | --- | --- |
| Frontend | `http://localhost:8082` | Nginx uses host networking. On Docker Desktop, enable host networking on a supported version (4.34+). Changing `FRONTEND_PORT` alone does not change the listener. |
| API | `http://localhost:8080/api/readiness` | `APP_PORT` controls the published port. If you change it, also update the frontend proxy target. |
| PostgreSQL | Compose network only | No database port is published to the host. Do not expose it publicly. |

For public access, terminate TLS at a reverse proxy in front of the frontend and restrict direct access to the API and frontend ports as appropriate.

## Operations and recovery

| Command | Purpose |
| --- | --- |
| `make docker-ps` | Show container state and health. |
| `make docker-logs` | Follow runtime logs. |
| `make docker-down` | Stop containers without deleting the PostgreSQL volume. |
| `make docker-up` | Restart the stack using the existing database and keys. |
| `make docker-backup` | Write a custom-format PostgreSQL dump to `backups/` by default. |

**Restore replaces database objects.** Confirm the target installation and dump before running `make docker-restore BACKUP=path/to/backup.dump CONFIRM_RESTORE=restore`. Keep PostgreSQL running. The [restore helper](../scripts/docker-restore.sh) stops the API and background writers before invoking `pg_restore`.

The helper currently calls a `schema-verify` service that is not defined in Compose. If `pg_restore` completed and the only failure is `no such service: schema-verify`, do not repeat the restore. Run the explicit `db verify` command above, then `make docker-up` after verification succeeds. If `pg_restore` itself failed, keep the writers stopped and investigate first.
