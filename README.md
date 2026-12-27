# Hardened Immich Server

[![CI](https://github.com/underhax/immich-docker/actions/workflows/ci.yml/badge.svg)](https://github.com/underhax/immich-docker/actions/workflows/ci.yml)
[![GitHub last commit](https://img.shields.io/github/last-commit/underhax/immich-docker)](https://github.com/underhax/immich-docker/commits/main)
[![GitHub issues](https://img.shields.io/github/issues/underhax/immich-docker)](https://github.com/underhax/immich-docker/issues)
[![GitHub repo size](https://img.shields.io/github/repo-size/underhax/immich-docker)](https://github.com/underhax/immich-docker)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

Minimal `FROM scratch` multi-arch (`linux/amd64`, `linux/arm64`) container image for [Immich](https://github.com/immich-app/immich) Server v4.

## Differences from the Official Image

- Minimal scratch image without a shell, package manager, or system utilities, containing only the Immich Server runtime, media tools, PostgreSQL client utilities, required shared libraries, CA certificates, and a static Go launcher.
- Strips unused CLI tools, backup utilities, build artifacts, and dangerous ImageMagick coders and filters, with normalized root ownership, no SUID/SGID bits, and read-only file permissions.
- Runs on a read-only root filesystem with all Linux capabilities dropped, privilege escalation disabled, isolated IPC, Docker init instead of tini, and temporary filesystems for runtime state.
- Works under any unprivileged numeric UID and GID without system user files inside the image, enforcing host-level access control on persistent volumes and Unix sockets.
- Replaces shell startup and curl healthcheck scripts with a single static Go binary that loads Docker secrets, sanitizes the runtime environment, locks core system paths, and runs loopback-only health checks.
- Excludes machine learning by default; run the official machine learning container separately if needed.
- Exposes no host ports and communicates with PostgreSQL and Valkey over Unix sockets and with a reverse proxy exclusively through the external frontend gateway network.

## Quick Start

If deploying behind [Angie Reverse Proxy](https://github.com/webstudiobond/angie-docker-compose), use its `data/conf.d/domains/immich.conf` config (the stack creates `frontend_gateway` automatically). Otherwise, create the shared network manually:

```bash
docker network create --subnet=172.20.0.0/16 frontend_gateway
```

1. Create an unprivileged system user and directories:

```bash
APP_UID=<CHOSEN_UID>
sudo useradd -M -d /home/immich -s /usr/sbin/nologin -u ${APP_UID} -U immich

sudo mkdir -p /home/immich/{postgres,storage,cache,secrets}
sudo chown root:immich /home/immich /home/immich/secrets
sudo chmod 0750 /home/immich /home/immich/secrets
sudo chown -R immich:immich /home/immich/{postgres,storage,cache}
sudo chmod 0700 /home/immich/{postgres,storage,cache}
```

2. Download manifests, generate secrets, and configure `.env`:

```bash
REPO="https://raw.githubusercontent.com/underhax/immich-docker/main"

sudo curl -fsSL ${REPO}/docker-compose.yaml -o /home/immich/docker-compose.yaml
sudo curl -fsSL ${REPO}/.env.example -o /home/immich/.env
sudo curl -fsSL ${REPO}/valkey.conf -o /home/immich/valkey.conf
sudo chown root:root /home/immich/{docker-compose.yaml,.env}
sudo chmod 0600 /home/immich/{docker-compose.yaml,.env}
sudo chown root:immich /home/immich/valkey.conf
sudo chmod 0440 /home/immich/valkey.conf

sudo sed -i "s/^APP_UID=.*/APP_UID=${APP_UID}/" /home/immich/.env
sudo sed -i "s/^APP_GID=.*/APP_GID=${APP_UID}/" /home/immich/.env

printf "db_%s" "$(pwgen -s -A 6 1)" | sudo tee /home/immich/secrets/db_name.txt >/dev/null
printf "u_%s" "$(pwgen -s -A 6 1)" | sudo tee /home/immich/secrets/db_user.txt >/dev/null
pwgen -s 64 1 | tr -d '\n' | sudo tee /home/immich/secrets/db_password.txt >/dev/null
sudo chown root:immich /home/immich/secrets/*.txt
sudo chmod 0440 /home/immich/secrets/*.txt
```

Optionally uncomment the external library mount or the `syncthing` service in `/home/immich/docker-compose.yaml`, and pin `IMMICH_VERSION`, `POSTGRES_VERSION`, or `VALKEY_VERSION` in `/home/immich/.env`.

3. Pull and start:

```bash
sudo docker compose -f /home/immich/docker-compose.yaml pull
sudo docker compose -f /home/immich/docker-compose.yaml up -d
```

## License & Attribution

This repository is licensed under the [MIT License](LICENSE).

Immich is open-source software licensed under the [GNU Affero General Public License v3.0](https://github.com/immich-app/immich/blob/main/LICENSE) and developed by the [Immich](https://github.com/immich-app/immich) project.
