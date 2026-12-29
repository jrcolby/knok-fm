#!/bin/bash
# Builds and restarts everything. Run on the server; `make deploy` does it for you.
set -euo pipefail
cd "$(dirname "$0")/.."

compose() { docker compose -f docker-compose.prod.yml "$@"; }

if [ ! -f .env.prod ]; then
    echo "❌ .env.prod not found. Copy .env.prod.example and fill in your values."
    exit 1
fi

# One at a time: the server has 1 GB of RAM. The site stays up while this runs.
for service in api bot worker web; do
    echo "🏗️  Building $service..."
    # Keep the running version. To roll back: docker tag knok-fm-api:previous
    # knok-fm-api (and so on), then docker compose up -d
    if docker image inspect "knok-fm-$service" >/dev/null 2>&1; then
        docker tag "knok-fm-$service" "knok-fm-$service:previous"
    fi
    compose build "$service"
done

echo "🚀 Starting services..."
compose up -d --remove-orphans
compose restart caddy # it doesn't notice Caddyfile changes by itself

echo "🧹 Cleaning up..."
./scripts/cleanup.sh

compose ps
