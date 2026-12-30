#!/usr/bin/env bash
#
# Creates the Docker network NAME and starts Postgres on it as NAME-db, then
# waits until it is reliably up. Used by the image smoke tests in ci.yml and
# release.yml.
#
# Usage: scripts/ci/start-smoke-postgres.sh NAME
set -euo pipefail

net="$1" db="$1-db"
docker network create "$net"
docker run -d --name "$db" --network "$net" \
  -e POSTGRES_DB=helpdesk -e POSTGRES_USER=helpdesk -e POSTGRES_PASSWORD=helpdesk \
  postgres:17-alpine

# A real query three times in a row, one second apart. pg_isready also answers
# for the temporary server initdb runs, so one success can be followed by the
# real server restarting and refusing connections.
ok=0
for i in $(seq 1 90); do
  if docker exec "$db" psql -U helpdesk -d helpdesk -c 'SELECT 1' >/dev/null 2>&1; then
    ok=$((ok + 1))
    [ "$ok" -ge 3 ] && { echo "postgres ready after ${i}s"; exit 0; }
  else
    ok=0
  fi
  sleep 1
done
echo "::error::postgres never became reliably ready"
docker logs "$db"
exit 1
