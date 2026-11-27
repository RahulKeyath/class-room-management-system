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
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Logs are text in development and JSON in production |

In production the API refuses to start with the development JWT key, an unencrypted database connection or a missing/open CORS policy.

### Frontend (`frontend/`)

| Variable | Default | Description |
| --- | --- | --- |
| `VITE_API_URL` | `http://localhost:8000` | API base URL |
| `VITE_ENABLE_DEMO_LOGIN` | `true` in `vite dev` (`.env.development`), off in builds | Demo sign-in shortcuts: credential autofill and the demo credentials in the help dialog |

## Security & Multi-Tenancy

- **Tenant scoping.** Every authenticated request acts for the institution in its token; handlers never take an institution from the request. Queries filter on `institution_id`, and PostgreSQL row-level security (migration `00013`) enforces the same boundary underneath: the API's pool sets `app.current_institution_id` on each connection it hands out (`internal/tenant`), and with no institution set, tenant tables read as empty.
- **Sessions.** Tokens carry the account's `token_version`; the API checks each request's account is still active, in the token's role and institution, and at that version (cached for 30 seconds). Bumping `users.token_version` signs the account out everywhere.
- **Rate limits.** Sign-in: 10 requests a minute per address, plus a growing back-off (up to 15 minutes) after 5 failed attempts on one account. Registration: 5 an hour per address. Limits are per API instance.
- **Email addresses are unique across all institutions.** An account belongs to one institution, and sign-in takes only an email and password. A person in two institutions (a visiting teacher, say) needs two addresses; supporting one login across institutions would need a membership table and an institution choice at sign-in.
- **Accounts created by enrolment or staff onboarding have no password** and cannot sign in until one is set. There is no invite or password-setup flow yet; until there is, an administrator sets the password out of band.

### Database roles

Superusers and roles with `BYPASSRLS` skip row-level security, and so does `crm_user`, the superuser docker-compose creates. In development that changes nothing. In production, connect the API as a restricted role so the policies bind:

1. Migration `00013` creates `crm_app` (`NOLOGIN`, no superuser, no `BYPASSRLS`) and grants it data access, including on tables added by later migrations. If the migrating role cannot create roles, it logs a notice instead: create the role and run that migration's grants by hand.
2. Give it a login: `ALTER ROLE crm_app LOGIN PASSWORD '<secret>';`
3. Set `DATABASE_URL` to connect as `crm_app`, and `MIGRATION_DATABASE_URL` to the owner.

Data migrations that must see every institution run unaffected: the migration connection sets `app.bypass_rls`. Request handlers never do.
