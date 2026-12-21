#!/usr/bin/env bash
set -euo pipefail

docker network create vikunja-ci
docker run -d --name vikunja-ci-db --network vikunja-ci \
  -e POSTGRES_PASSWORD=ci-database-password -e POSTGRES_USER=vikunja -e POSTGRES_DB=vikunja postgres:18-alpine
cleanup() {
  docker logs vikunja-ci-app || true
  docker rm -f vikunja-ci-app vikunja-ci-db >/dev/null || true
  docker network rm vikunja-ci >/dev/null || true
}
trap cleanup EXIT
for attempt in $(seq 1 60); do
  if docker exec vikunja-ci-db pg_isready -U vikunja; then break; fi
  sleep 1
done
mkdir -p /tmp/vikunja-ci-files
sudo chown 1000:1000 /tmp/vikunja-ci-files
sudo chmod 700 /tmp/vikunja-ci-files

start_app() {
  docker run -d --name vikunja-ci-app --network vikunja-ci -p 127.0.0.1:18080:3456 \
    -v /tmp/vikunja-ci-files:/app/vikunja/files \
    -e VIKUNJA_DATABASE_TYPE=postgres -e VIKUNJA_DATABASE_HOST=vikunja-ci-db \
    -e VIKUNJA_DATABASE_USER=vikunja -e VIKUNJA_DATABASE_PASSWORD=ci-database-password \
    -e VIKUNJA_DATABASE_DATABASE=vikunja -e VIKUNJA_DATABASE_SSLMODE=disable \
    -e VIKUNJA_SERVICE_PUBLICURL=http://127.0.0.1:18080/ \
    -e VIKUNJA_SERVICE_SECRET=ci-isolated-service-secret-for-upgrade-verification \
    -e VIKUNJA_MAILER_ENABLED=false -e VIKUNJA_LOG_LEVEL=WARNING \
    -e VIKUNJA_WEBHOOKS_ENABLED=true "$1"
  ready
}
ready() {
  for attempt in $(seq 1 90); do
    if curl -fsS http://127.0.0.1:18080/api/v1/info >/tmp/vikunja-info.json; then return; fi
    test "$(docker inspect --format '{{.State.Running}}' vikunja-ci-app)" = true || break
    sleep 1
  done
  return 1
}

# Seed the exact production version in an isolated database before the upgrade.
start_app ghcr.io/safrano9999/vikunja-safrano9999@sha256:423beb98728c4e4eba80c0bee5d2195c6bc86fc67ca085dd7d788415ffdbdeb5
docker exec vikunja-ci-app /app/vikunja/vikunja user create \
  --username ci-reviewer --email ci-reviewer@example.org --password "$CI_USER_PASSWORD"
python3 .github/scripts/mcp-smoke.py setup
docker stop -t 15 vikunja-ci-app
docker rm vikunja-ci-app

start_app "vikunja-candidate:$GITHUB_SHA"
python3 .github/scripts/mcp-smoke.py resume
python3 .github/scripts/mcp-smoke.py setup
docker restart -t 15 vikunja-ci-app
ready
python3 .github/scripts/mcp-smoke.py resume
docker stop -t 15 vikunja-ci-app
docker rm vikunja-ci-app
