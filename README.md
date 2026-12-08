# Classroom Management System

> **Node**: `>=18` · **Go**: `>=1.22` · **PostgreSQL**: `16+`

## Getting Started

```bash
# Clone and install
git clone https://github.com/RahulKeyath/class-room-management-system.git
cd class-room-management-system
npm install

# Start all services (Postgres, Go API, Next.js)
make up

# Or run individually:
make db          # start PostgreSQL only
make api         # run Go API locally
make frontend    # run Next.js dev server
```

## Project Structure

```
├── package.json              # npm workspace root
├── docker-compose.yml        # Local dev containers
├── Makefile                  # Helper commands
├── backend/                  # Go API (Chi + pgx + sqlc)
│   ├── cmd/api/main.go       # Entry point
│   ├── internal/             # Domain modules
│   └── sql/                  # Schema & queries
└── frontend/                 # Next.js 14 (App Router)
    ├── src/app/              # Routes
    ├── src/components/ui/    # Shadcn UI components
    ├── src/features/         # Domain-driven features
    └── src/lib/              # Utilities & API client
```

## Useful Commands

| Command           | Description                           |
| ----------------- | ------------------------------------- |
| `make up`         | Start all services via Docker Compose |
| `make down`       | Stop all services                     |
| `make api`        | Run Go API locally                    |
| `make frontend`   | Run Next.js dev server                |
| `make generate`   | Run sqlc code generation              |
| `make test`       | Run Go tests                          |

## Environment Variables

### API (`backend/`)

| Variable | Default | Description |
| --- | --- | --- |
| `APP_ENV` | `development` | `production` turns on the startup safeguards below and changes the defaults marked † |
| `DATABASE_URL` | `postgres://crm_user:crm_password@localhost:5433/classroom_db?sslmode=disable` | Connection requests are served from; in production, a restricted role such as `crm_app` (see *Database roles*) |
| `MIGRATION_DATABASE_URL` | `DATABASE_URL` | Connection migrations run over, as the schema owner |
| `JWT_SECRET` | insecure development key | Signs auth tokens; production requires a private key of at least 32 bytes |
| `PORT` | `8000` | API server port |
| `CORS_ALLOWED_ORIGINS` | none | Comma-separated portal origins, e.g. `https://portal.example.edu`. Development also allows any `localhost` origin; production requires this and refuses `*` |
| `ENABLE_DEMO_SEED` | `true` (†`false`) | Seeds the demo institutions, accounts and records at startup. Demo accounts are only ever created on the demo institutions' domains |
| `ALLOW_SELF_REGISTRATION` | `true` (†`false`) | Lets anyone register an institution from the sign-in screen |
| `PLATFORM_ADMIN_SECRET` | none | With self-registration off, callers sending it as `X-Platform-Admin-Secret` may still register institutions |
| `TRUST_PROXY` | `false` | Take the client address (for rate limits) from the last `X-Forwarded-For` entry; set only behind a proxy you run |
| `ALLOW_INSECURE_DB` | `false` | Permit `sslmode=disable` in production, for a database on a private network |
| `DB_MAX_CONNS` / `DB_MIN_CONNS` | `25` / `2` | Connection pool size per API instance |
| `DB_STATEMENT_TIMEOUT_SECONDS` | `30` | Longest PostgreSQL runs one API statement before cancelling it (`0` turns it off) |
| `REQUEST_TIMEOUT_SECONDS` | `30` | Longest a request may run |
| `AUDIT_RETENTION_MONTHS` | `24` | Whole months of audit trail kept; older months are dropped daily (`0` keeps everything) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Logs are text in development and JSON in production |

In production the API refuses to start with the development JWT key, an unencrypted database connection or a missing/open CORS policy.

### Frontend (`frontend/`)

| Variable | Default | Description |
| --- | --- | --- |
| `VITE_API_URL` | `http://localhost:8000` | API base URL |
| `VITE_ENABLE_DEMO_LOGIN` | `true` in `vite dev` (`.env.development`), off in builds | Demo sign-in shortcuts: the demo accounts listed in the sign-in help dialog, each with a button that fills it in |

## Security & Multi-Tenancy

- **Tenant scoping.** Every authenticated request acts for the institution in its token; handlers never take an institution from the request. Queries filter on `institution_id`, and PostgreSQL row-level security (migration `00013`) enforces the same boundary underneath: the API's pool sets `app.current_institution_id` on each connection it hands out (`internal/tenant`), and with no institution set, tenant tables read as empty.
- **Sessions.** Tokens carry the account's `token_version`; the API checks each request's account is still active, in the token's role (by id and key) and institution, with that role active, and at that version (cached for 30 seconds). Bumping `users.token_version` signs the account out everywhere.
- **Permissions, not role names.** What an account may do is the permissions its role grants (`internal/rbac`, mirrored in `frontend/src/lib/permissions.ts`), never the role's key: institutions edit the default roles and create their own (an "Exam Coordinator", say), and both take effect on the next request. Grants are cached per role (30 seconds, and dropped at once when this instance edits a role), so checking them costs no query. Without an oversight permission (`attendance.edit`, `gradebook.oversight`, `syllabus.manage`/`syllabus.view`), attendance, grading and syllabus delivery reach only the sections the account teaches; the self-service permissions (`*.self`) reach only the account's own student profile or its linked wards. A role granting `system.*` can only be handed out by an account holding `system.roles` (`system.users` for `system.users`/`system.audit`), and no change may leave an institution without an active account that can manage roles.
- **Adding a feature.** Add its permission to `rbac.Catalog` (and `PERMISSIONS` in the frontend; a test fails if the two differ), wrap each API route in `httpx.RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions` (`TestAllAuthenticatedRoutesDeclarePermissionPolicy` fails for a route without a policy), and give the page an entry in `FEATURE_REGISTRY` and a `<PermissionGuard path="…">` (a frontend test fails for a page without them). Grant it to the default roles in `role.DefaultInitialRoles`, and to existing institutions' roles in a migration.
- **Audit trail.** Every committed change (roles, departments, staff, students, academics, timetable, attendance registers, gradebook, syllabus, registration) writes one event into `audit_logs` inside its own transaction (`audit.LogTx`), so a rolled-back change leaves none and a committed one is never missing; a bulk save (a register, a mark sheet, a curriculum copy) is one summary event. Sign-ins (succeeded, failed, throttled) and requests a route's policy refuses go through a bounded background writer (`audit.AsyncWriter`) that never blocks a request and drains on shutdown; sign-ins naming an institution that does not exist are only logged. Passwords, tokens and hashes are redacted, and each event's details are capped at 8 KB. The table is append-only (`crm_app` may only `SELECT`/`INSERT`, and a trigger refuses updates and deletes, bar an institution's deletion cascading and an account's deletion clearing `actor_user_id`), partitioned by month (made ahead at startup and daily, as the owner over `MIGRATION_DATABASE_URL`, one API instance at a time, with a default partition so a write never fails) and pruned by dropping whole months (`AUDIT_RETENTION_MONTHS`). Rows that reach the default partition are moved into their month's partition once it is due, and expire with retention too (migration `00023` swaps the default partition out whole rather than deleting from it). Expired months are detached and dropped; PostgreSQL refuses a concurrent detach while a default partition exists, so the detach takes a brief exclusive lock, waiting at most 5 seconds before retrying the next day. Search runs through one trigram index over the event's text fields and the actors' names and emails, planned per search. Accounts granted `system.audit` read it at **Audit Logs** (`/api/v1/audit-logs`, paged by cursor; `/stats`; `/export`, a CSV of up to 10,000 events with spreadsheet formulas neutralized, itself recorded as `audit.exported`).
- **Announcements and notifications.** Broadcasts (migration `00024`) are one row each, with the few selectors they are addressed by (grades, sections, roles, students or accounts); who receives one is worked out when each account reads, from its own placement and active class enrolments, its active wards' and its role, so publishing to a whole school writes two rows. Read state is sparse: a receipt per item an account opens (or marks unread again, which overrides the watermark for that item alone, migration `00026`), and one watermark per account for "mark all as read", which also ends the unread overrides up to its cutoff. Nothing addressed to an account can be dismissed or hidden from it (dismissal was removed in migration `00025`). A broadcast goes live when its `publish_at` passes and leaves feeds at its `expires_at`, with no worker. An account's feed and bell find their candidates through the selectors index (one index range per selector type), then apply the exact rule, so they never read the institution's other accounts' alerts. The bell counts up to 100 ("99+") from what was published since the account's watermark, lists newest first (`sort=recent`, so standing pinned notices never hide what just arrived), and marks all read up to the newest unread item (`latest_unread_at`); the inbox lists pinned items first and marks all read only from its All and Unread views, unsearched and without a date range. The inbox and the studio both filter by a range of publish days (`from`/`to`: RFC 3339 times, or `YYYY-MM-DD` days in UTC; the portal sends the viewer's local days). `announcements.read` receives; `announcements.send` writes only to the sections and students its account teaches, unpinned, and changes only its own broadcasts; `announcements.manage` writes to any audience, pins, schedules, and edits or archives anyone's. Every broadcast's creation, edit and archiving is audited. Results released in the gradebook and students marked absent raise alerts inside the transaction that releases or saves them (to the section's or grade's learners and guardians, and to the absent student's guardians), deduplicated per assessment and per student and day; renaming released results renames their alert in place, and withdrawn results and corrected absences retract them. Accounts read them at **Announcements** and the header's bell (`/api/v1/notifications`, `/api/v1/announcements`).
- **Tests, exams and events.** Bookings (migration `00027`) put a test, exam or event into a venue (a classroom, exam hall, lab, auditorium, ground, library or other area; rooms the timetable already used were backfilled as classrooms) for an audience addressed as announcements are, by a few selectors resolved when each account reads. Two confirmed bookings (scheduled or completed) of one venue, or of one supervisor, can never overlap: `btree_gist` exclusion constraints on `tstzrange(starts_at, ends_at, '[)')` decide between concurrent writers, so back-to-back bookings are fine and a lost race answers `409` with the bookings it ran into (a deadlock between two simultaneous inserts is retried, then answers the same way). Drafts and cancelled bookings hold nothing. Times are sent as RFC 3339 with the booker's own UTC offset, stored in UTC to the millisecond, and the offset is kept: the timetable is checked against the booker's local weekday and times. `POST /api/v1/schedules/check-conflicts` previews a booking: venue and supervisor double-bookings block it; overlapping bookings for the same learners, timetable classes in the room, of the learners or taught by the supervisor, and more people than seats only warn. `scheduling.self` reads one's own schedule (classes', wards' (one at a time with `ward_id`), duties and own bookings; never drafts); `scheduling.view` the school's board and venue availability (a window of at most 31 days); `scheduling.book` books for the sections and students its account teaches, supervised by itself, and changes only its own bookings; `scheduling.manage` manages venues, books for any audience, assigns any supervisor and changes anyone's. A venue with bookings to come cannot be deactivated; an inactive one keeps its history and takes no new booking. Confirming, moving and cancelling a booking raise (or update) one alert per booking inside the same transaction; a moved or cancelled booking's alert is republished as unread news. Every change is audited under `scheduling`. Accounts use it at **Schedules** (`/api/v1/schedules`).
- **Rate limits.** Sign-in: 10 requests a minute per address, plus a growing back-off (up to 15 minutes) after 5 failed attempts on one account (an email at one institution, so failures at one school never slow sign-ins at another). Registration: 5 an hour per address. Limits are per API instance.
- **Sign-in names the institution.** `POST /api/v1/auth/login` takes `institution_id`, `email` and `password`, and only ever checks the institution's own account for that email (migration `00020`). An email unknown at the institution, one whose account belongs to another institution and a wrong password all get the same `401 invalid email or password`, after the same Argon2id work.
- **Email addresses are unique per institution**, case-insensitively. The same address can hold independent accounts at two institutions (a student who transfers, a parent or teacher at two schools), each with its own password; enrolment and staff onboarding at one institution never touch another's account for the email.
- **The institution directory is searched, never listed.** `GET /api/v1/institutions?q=` requires a search term and returns at most 50 matches; `GET /api/v1/institutions/{id}` returns one entry (the sign-in screen uses it for the institution it remembers).
- **Accounts created by enrolment or staff onboarding have no password** and cannot sign in until one is set. There is no invite or password-setup flow yet; until there is, an administrator sets the password out of band.

### Database roles

Superusers and roles with `BYPASSRLS` skip row-level security, and so does `crm_user`, the superuser docker-compose creates. In development that changes nothing. In production, connect the API as a restricted role so the policies bind:

1. Migration `00013` creates `crm_app` (`NOLOGIN`, no superuser, no `BYPASSRLS`) and grants it data access, including on tables added by later migrations. If the migrating role cannot create roles, it logs a notice instead: create the role and run that migration's grants by hand.
2. Give it a login: `ALTER ROLE crm_app LOGIN PASSWORD '<secret>';`
3. Set `DATABASE_URL` to connect as `crm_app`, and `MIGRATION_DATABASE_URL` to the owner.

Data migrations that must see every institution run unaffected: the migration connection sets `app.bypass_rls`. Request handlers never do.
