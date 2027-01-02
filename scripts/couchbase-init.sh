#!/usr/bin/env bash
set -euo pipefail

export PATH="/opt/couchbase/bin:$PATH"

HOST="${COUCHBASE_HOST:-couchbase}"
USER="${COUCHBASE_USERNAME:-Administrator}"
PASS="${COUCHBASE_PASSWORD:-password}"
BUCKET="${COUCHBASE_BUCKET:-nsosyal}"
SCOPE="${COUCHBASE_SCOPE:-app}"

echo "[cb-init] Waiting for Couchbase at http://${HOST}:8091 ..."
for i in $(seq 1 60); do
  if curl -sf "http://${HOST}:8091/pools" >/dev/null 2>&1; then
    break
  fi
  sleep 2
done

# 1. Initialize single-node cluster (idempotent)
if ! curl -sf -u "${USER}:${PASS}" "http://${HOST}:8091/pools/default" >/dev/null 2>&1; then
  echo "[cb-init] Initializing cluster..."
  couchbase-cli cluster-init \
    -c "${HOST}:8091" \
    --cluster-username "${USER}" \
    --cluster-password "${PASS}" \
    --services data,index,query \
    --cluster-ramsize 256 \
    --cluster-index-ramsize 256 \
    --index-storage-setting default
else
  echo "[cb-init] Cluster already initialized."
fi

# 2. Create bucket (idempotent)
if ! curl -sf -u "${USER}:${PASS}" "http://${HOST}:8091/pools/default/buckets/${BUCKET}" >/dev/null 2>&1; then
  echo "[cb-init] Creating bucket '${BUCKET}'..."
  couchbase-cli bucket-create \
    -c "${HOST}:8091" \
    -u "${USER}" -p "${PASS}" \
    --bucket "${BUCKET}" \
    --bucket-type couchbase \
    --storage-backend couchstore \
    --bucket-ramsize 256 \
    --bucket-replica 0 \
    --enable-flush 1 \
    --wait
else
  echo "[cb-init] Bucket '${BUCKET}' already exists."
fi

# 3. Create scope & collections (idempotent)
echo "[cb-init] Ensuring scope '${SCOPE}' and collections 'posts', 'comments'..."
curl -sS -u "${USER}:${PASS}" -X POST \
  "http://${HOST}:8091/pools/default/buckets/${BUCKET}/scopes" \
  -d "name=${SCOPE}" >/dev/null || true

for COLL in posts comments; do
  curl -sS -u "${USER}:${PASS}" -X POST \
    "http://${HOST}:8091/pools/default/buckets/${BUCKET}/scopes/${SCOPE}/collections" \
    -d "name=${COLL}" >/dev/null || true
done

# 4. Wait for Query service (:8093) to accept SQL++ and create secondary indexes
echo "[cb-init] Waiting for Query service at http://${HOST}:8093 ..."
for i in $(seq 1 60); do
  if curl -sf -u "${USER}:${PASS}" "http://${HOST}:8093/query/service" \
      --data-urlencode 'statement=SELECT 1' | grep -q '"status": "success"'; then
    break
  fi
  sleep 2
done

# Give collection metadata a brief moment to propagate to Query/Index nodes
sleep 3

create_index() {
  local stmt="$1"
  local resp=""
  for attempt in $(seq 1 20); do
    resp=$(curl -sS -u "${USER}:${PASS}" "http://${HOST}:8093/query/service" \
      --data-urlencode "statement=${stmt}")
    if echo "${resp}" | grep -q '"status": "success"'; then
      echo "[cb-init] Index OK: ${stmt}"
      return 0
    fi
    sleep 2
  done
  echo "[cb-init] Failed to create index: ${stmt} -> ${resp}" >&2
  return 1
}

create_index "CREATE INDEX idx_posts_author_created IF NOT EXISTS ON \`${BUCKET}\`.\`${SCOPE}\`.\`posts\`(authorId, createdAt DESC, id DESC)"
create_index "CREATE INDEX idx_comments_post_created IF NOT EXISTS ON \`${BUCKET}\`.\`${SCOPE}\`.\`comments\`(postId, createdAt ASC, id ASC)"

echo "[cb-init] Couchbase initialization complete."
