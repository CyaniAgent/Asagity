# Manual Database Installation Guide

> Applies when you install PostgreSQL + Valkey yourself instead of letting
> `versetool db install` drive Docker / Podman / a package manager.
> After finishing, run `versetool db install manual` (REPL) or
> `versetool db install panel` (script form) to write `.env` and verify.

Asagity needs:

- **PostgreSQL** reachable at `127.0.0.1:5432` with one database and login role.
- **Valkey** reachable at `127.0.0.1:6379` (no password required locally).

## 1. Containers (recommended)

Docker:

```bash
export POSTGRES_PASSWORD='<choose-a-strong-password>'
docker compose -f container/docker/docker-compose-only-db.yaml up -d
```

Podman (rootless; needs `podman-compose`, or use `versetool db install podman`,
which falls back to plain `podman run`). For throwaway development data,
`versetool start dev` uses the `*-dev-db.yaml` variants (tmpfs storage,
fsync/AOF off) instead of the persistent files above:

```bash
export POSTGRES_PASSWORD='<choose-a-strong-password>'
podman compose -f container/podman/podman-compose-only-db.yaml up -d
```

> **Autostart (rootless Podman):** the compose files declare
> `restart: unless-stopped`, but rootless containers only honor restart
> policies at boot when user lingering is enabled:
>
> ```bash
> sudo loginctl enable-linger "$USER"   # once; `versetool db install podman` warns when missing
> loginctl show-user "$USER" -p Linger  # expect Linger=yes
> ```
>
> Without linger, containers return at first login instead of at boot.
> Podman Desktop on macOS/Windows manages its VM itself and needs no linger.

## 2. Linux package managers

Debian / Ubuntu (Valkey package exists on Debian trixie and Ubuntu 24.10+;
on older releases install `redis-server` instead — protocol-compatible but
not the official Valkey configuration):

```bash
sudo apt-get update
sudo apt-get install -y postgresql valkey   # or: redis-server
sudo systemctl enable --now postgresql valkey
```

Fedora / RHEL (dnf; the `yum` variant works the same on older releases):

```bash
sudo dnf install -y postgresql-server valkey
sudo postgresql-setup --initdb
sudo systemctl enable --now postgresql valkey
```

Arch Linux (both are in the official `extra` repository):

```bash
sudo pacman -S --needed postgresql valkey
sudo -u postgres initdb -D /var/lib/postgres/data
sudo systemctl enable --now postgresql valkey
```

openSUSE:

```bash
sudo zypper install postgresql-server valkey
sudo postgresql-init
sudo systemctl enable --now postgresql valkey
```

## 3. macOS

Homebrew (works on every supported macOS version):

```bash
brew install postgresql@17 valkey
brew services start postgresql@17
brew services start valkey
```

Apple Container (Apple silicon + macOS 26 or later only; still experimental):

```bash
container system start
container run -d --name asagity_postgres \
  -e POSTGRES_USER=asagity -e POSTGRES_PASSWORD='<password>' -e POSTGRES_DB=asagity_db \
  -p 5432:5432 docker.io/library/postgres:19-alpine
container run -d --name asagity_valkey \
  -p 6379:6379 docker.io/valkey/valkey:9-alpine valkey-server --appendonly yes
```

Docker Desktop (current and previous two macOS releases) and Podman Desktop
(macOS 12+) work with the compose files from section 1.

## 4. Windows

There is no official native Valkey build for Windows. Recommended: install
WSL2 with Ubuntu and follow the Linux instructions inside it, running
`versetool` there as well. PostgreSQL alone can be installed with the
official Windows installer, but Valkey still needs WSL or a Redis-compatible
alternative such as Memurai.

## 5. Create the database and user (package installs)

```sql
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'asagity') THEN
    CREATE ROLE "asagity" LOGIN PASSWORD '<password>';
  END IF;
END $$;
SELECT 'CREATE DATABASE "asagity_db" OWNER "asagity"'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'asagity_db') \gexec;
```

Run it as the `postgres` OS user, e.g. `sudo -u postgres psql`.

## 6. Configuration written to `.env`

`versetool db install` writes (and preserves everything else in the file):

| Key | Value |
|---|---|
| `DB_HOST` / `DB_PORT` | `127.0.0.1` / `5432` |
| `DB_USER` / `DB_PASSWORD` / `DB_NAME` | as chosen during install |
| `VALKEY_ADDR` | `127.0.0.1:6379` |
| `POSTGRES_*` | mirrors of the DB values for compose |

## 7. Verify

```bash
pg_isready -h 127.0.0.1 -p 5432
valkey-cli -p 6379 ping        # or: redis-cli -p 6379 ping
versetool doctor               # database-tcp / valkey-tcp checks
```

## 8. Troubleshooting

- **Port already in use**: stop the other PostgreSQL/Valkey, or change
  `DB_PORT`/`VALKEY_PORT` consistently in `.env` *and* the compose files.
- **Password authentication failed**: the role password differs from
  `DB_PASSWORD` in `.env`; reset it with §5 or re-run the installer.
- **Compose refuses to start**: `POSTGRES_PASSWORD` must be non-empty in the
  environment of the compose process.
