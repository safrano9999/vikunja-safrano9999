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
mkdir -p /tmp/vikunja-ci-files /tmp/vikunja-ci-powermove
sudo chown 1000:1000 /tmp/vikunja-ci-files /tmp/vikunja-ci-powermove
sudo chmod 700 /tmp/vikunja-ci-files /tmp/vikunja-ci-powermove

start_app() {
  docker run -d --name vikunja-ci-app --network vikunja-ci -p 127.0.0.1:18080:3456 \
    -v /tmp/vikunja-ci-files:/app/vikunja/files \
    -v /tmp/vikunja-ci-powermove:/run/vikunja/powermove \
    -e VIKUNJA_DATABASE_TYPE=postgres -e VIKUNJA_DATABASE_HOST=vikunja-ci-db \
    -e VIKUNJA_DATABASE_USER=vikunja -e VIKUNJA_DATABASE_PASSWORD=ci-database-password \
    -e VIKUNJA_DATABASE_DATABASE=vikunja -e VIKUNJA_DATABASE_SSLMODE=disable \
    -e VIKUNJA_SERVICE_PUBLICURL=http://127.0.0.1:18080/ \
    -e VIKUNJA_SERVICE_SECRET=ci-isolated-service-secret \
    -e VIKUNJA_MAILER_ENABLED=false -e VIKUNJA_LOG_LEVEL=WARNING \
    -e VIKUNJA_POWERMOVE_EPHEMERAL="$2" "$1"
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
start_app docker.io/vikunja/vikunja@sha256:e2204a1c1c6a81e833c2b3a5442be182ca2335b54c2e7e37578cc3fe12a27cfc 0
docker exec vikunja-ci-app /app/vikunja/vikunja user create \
  --username ci-reviewer --email ci-reviewer@example.org --password "$CI_USER_PASSWORD"
docker stop -t 15 vikunja-ci-app
docker rm vikunja-ci-app

for mode in 0 1; do
  start_app "vikunja-candidate:$GITHUB_SHA" "$mode"
  python3 .github/scripts/mcp-smoke.py setup "$mode"
  docker restart -t 15 vikunja-ci-app
  ready
  python3 .github/scripts/mcp-smoke.py resume
  docker stop -t 15 vikunja-ci-app
  docker rm vikunja-ci-app
done
