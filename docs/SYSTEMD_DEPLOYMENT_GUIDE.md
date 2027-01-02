# systemd Deployment Guide

## Units

- `deploy/systemd/trademind-api.service` — main API + in-process workers
- `deploy/systemd/trademind-worker.service` — placeholder (workers run in API process)

## Install

```bash
sudo cp deploy/systemd/trademind-api.service /etc/systemd/system/
sudo mkdir -p /etc/trademind
sudo cp .env.example /etc/trademind/trademind.env
sudo chmod 600 /etc/trademind/trademind.env
# set APP_ENV=production and inject/edit server secrets
sudo systemctl daemon-reload
sudo systemctl enable --now trademind-api
```

## Migrations

The backend applies [embedded SQL migrations](MIGRATION_LOCK_DESIGN.md) before serving requests. The existing startup command includes this step.

```bash
cd backend && go run ./cmd/server/
```

PostgreSQL instances use the same advisory lock. Wait for the first instance to finish migration and become ready before routing traffic.

## Logs

`journalctl -u trademind-api -f`
