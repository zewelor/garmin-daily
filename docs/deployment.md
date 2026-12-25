# Deployment

GarminDaily runs one command and exits. Use cron, a systemd timer or a Kubernetes
CronJob to schedule it. It does not require a specific PostgreSQL operator,
secret manager or GitOps system.

## Prepare the database

PostgreSQL **18 or newer** is required. `migrate`, `sync` and `sync-activities`
reject older servers before modifying the database. Dry-run does not connect
to PostgreSQL.

1. Create a PostgreSQL database or schema for one Garmin account, with a role
   allowed to create its tables. Additional accounts need separate databases
   or schemas.
2. Supply the [database settings](usage.md#configuration) and
   `GARMIN_API_KEY` through your secret manager or process environment. Keep real
   values out of Git and command-line arguments.
3. Pin `ghcr.io/zewelor/garmin-daily` to the digest in the publication job summary.
4. Run `migrate` against the selected database/schema. It creates or upgrades
   all six data tables and records versions in `schema_migrations`, in one
   transaction. Repeating it is safe; run it before syncing a new release.
5. Import an explicit range with `sync --from YYYY-MM-DD --to YYYY-MM-DD`, check
   the daily dates, activity and weight summaries, then repeat it. With unchanged
   source data, all writes should report `changed_rows=0`.

When upgrading from `DATABASE_URL` or `PG*`, move the host, database, user and
password into `DB_HOST`, `DB_NAME`, `DB_USER` and `DB_PASSWORD` for both migration
and sync jobs. Deploy the new settings together with the new image. Set
`DB_PORT` for a non-default port and preserve any stricter TLS mode in
`DB_SSLMODE`. For a custom schema, set `PGOPTIONS=-c search_path=my_schema`
on both jobs. The local Compose database uses `DB_SSLMODE=disable`.

## Upgrade an existing database

Run `migrate` with the schema-owner role before using this release. This is the
same command used for fresh installations. It creates `schema_migrations` if
needed, requires consecutive versions with the expected names and rejects
versions newer than the application knows. It retains existing history,
including `applied_at`, and applies only pending migrations.

Without history, it runs all SQL steps from the beginning. Existing application
tables without history are not adopted: conflicting tables cause an explicit
SQL error and the entire migration is rolled back. There is no schema detection
or automatic reset. For an intentional rebuild, use a fresh dedicated database
or schema, run `migrate` and re-import the required date range.

Existing data is retained; new measurement columns begin as `NULL`. Re-import a
date range to populate them.

Migrations are transactional and serialized per schema. A repeated run applies
no pending steps again, including migrations that change data without changing
table structure. SQL errors and invalid history fail explicitly; inspect the
discrepancy before retrying.

**A valid history is trusted.** `migrate` does not compare application tables or
migration metadata against a structural model. Manual changes to column types,
constraints or other table structure may remain undetected until a later SQL
operation fails. SQL and history-read errors remain visible. Keep migration
history and tables together when backing up or restoring; deleting only the
history table does not prepare a database for re-import.

Run this separate command in the deployment's existing migration Job or GitOps
PreSync hook. `sync` and `sync-activities` do not run migrations; `--dry-run`
still does not connect to PostgreSQL. For incompatible changes, stop writers,
run `migrate`, verify the result and restart writers. A PreSync hook alone does
not stop existing writers, and reverting an image does not undo a database change.

The migration role needs permission to alter existing tables and create tables.
Grant the runtime writer access to `weight_measurements` and grant `SELECT` to
any existing read-only role, using the same roles as the other data tables.
Migration metadata does not require runtime writer access.

### Add a migration

Add a local SQL file, embed it and append its name and SQL to `migrations` in
`cmd/garmin-daily/migrations.go`. Add the file to `.dockerignore` and the image
inputs in `.github/workflows/ci.yml`. List order defines version numbers. Keep
applied SQL files and names unchanged. Add a behavior test covering the upgrade
and a repeat run, including data preservation or correction as appropriate.

There are no fingerprints or legacy schema-recognition rules to update.

## Schedule synchronization

For example:

```sh
garmin-daily sync --last-days 3 --timezone Europe/London
```

`sync` imports daily rows first, committing each date, then synchronizes all
activities whose source-local start date falls within the same inclusive range.
It fetches and validates every activity page before writing, then commits the
activity summaries and exercise snapshots in one range transaction. Finally,
it fetches all weight measurements for that range and upserts them in a separate
transaction. An API or database failure exits nonzero while earlier committed
steps remain; each activity/weight batch has no partial writes.

To backfill activities without repeating daily requests, run for example:

```sh
garmin-daily sync-activities --last-days 90 --timezone Europe/London
```

`sync-activities` accepts the same inclusive `--from`/`--to` and rolling
`--last-days`/`--timezone`/`--exclude-today` flags as `sync`.

Choose the IANA timezone matching your Garmin account. This imports today and
the previous two calendar dates. To import three completed dates ending
yesterday, use:

```sh
garmin-daily sync --last-days 3 --timezone Europe/London --exclude-today
```

`--exclude-today` requires an explicit `--last-days` range. It selects yesterday
and the previous `N−1` calendar dates in the chosen timezone, regardless of the
execution hour or daylight-saving transitions. Repeating a rolling window picks
up late corrections. Choose the window length and schedule for your own use;
neither is hardcoded in the application.

Allow only one writer against the same tables at a time. For Kubernetes, use:

| Setting | Value or purpose |
| --- | --- |
| `concurrencyPolicy` | `Forbid` |
| `restartPolicy` | `Never` |
| `backoffLimit` | `0` |
| `activeDeadlineSeconds` | An explicit deadline suited to the date range. |

Run manual Jobs sequentially as well; CronJob concurrency policy does not prevent
them from overlapping. Monitor exit codes and logs. If Garmin returns a decoded
sleep response with an unusable date, `sync` leaves that whole day untouched
and continues with later daily dates. It reports each rejected date and exits
nonzero before activities and weights. Other failures stop the range immediately.
To diagnose a rejection, check the error on stderr. The `root` field classifies
the date as missing, null, invalid or mismatched. The `metadata` field indicates
whether the sleep metadata date matches (absent, null or empty counts as missing).
The `nap` and `nightly` flags indicate only whether the nap field and any modeled
nightly field respectively have non-null values. Avoid collecting dry-run stdout
for diagnosis because it contains health data.

Earlier committed daily dates remain; activity changes are committed as one
range and roll back together on a write failure. Rerun the range to resume.

## Container runtime

The image runs as UID/GID `65532:65532`. Use a read-only root filesystem,
drop all capabilities and enable `no-new-privileges`.

Allow DNS resolution, outbound HTTPS to Garmin and connections to PostgreSQL.
The application needs no writable filesystem, persistent volume, Service,
Ingress or HTTP server. CA certificates and IANA timezone data are included.

See the [README](../README.md#quick-start) for `docker run` and local Compose
examples. Publishing the image does not migrate a database or deploy anything
to an existing environment.

## Image publication

CI verifies every pull request and push to `main`. CI builds the production
image and smoke-tests migration when image inputs, the Compose fixture, or
the CI workflow change, and on manual runs.

After verification, a push to `main` can publish `latest` and a tag with the
full commit SHA when the complete push changes a production image input. Inputs
include the Dockerfile, Docker context rules, Go module files, production Go
source, embedded SQL migrations and the license. A newer commit on `main` that
changes an image input supersedes an older push, even if the newer run fails
or the change is later reverted. Changes to tests, local Compose, and CI tooling
can still run verification and leave an earlier image push eligible.

Pull requests run verification with read-only repository access. To publish
manually, select `main` under **Actions → CI → Run workflow** and choose a mode.
The default `diagnostic` mode publishes `manual-<short-sha>`. Use
`recover_latest` to publish `latest` and the full commit SHA even after a
push that only changed documentation, tests, or tooling. Recovery fails if
`main` advances before the publication check. Start a new recovery run on
`main` in that case. The workflow summary records the published image digest.
Published builds normalize timestamps and use static OCI labels to keep the
index digest stable with identical runtime inputs and build settings. CI
publishes a separate GitHub build provenance attestation for that digest.
An attestation error fails the job after the image has been pushed. Use
`recover_latest` to retry publication and attestation of the current `main`
image, or rerun `diagnostic` for a diagnostic image.

## Backups and dashboards

Configure PostgreSQL backups and verify a restore before relying on the stored
history. Use a separate read-only role for dashboards. The included
[Grafana dashboard](../dashboards/README.md) documents import, reader grants and
file provisioning. Field mappings and units are documented in the [data model](data-model.md).

When replacing another importer, compare the same date range and measurements
first. Switch schedules after verification, preserving the existing history and
a way to resume the previous process.
