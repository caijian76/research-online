#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"

DEPLOY_ENV_FILE="${DEPLOY_ENV_FILE:-$ROOT/deploy/deploy.env}"
if [ -f "$DEPLOY_ENV_FILE" ]; then
  echo "==> loading deploy env: $DEPLOY_ENV_FILE"
  set -a
  # shellcheck disable=SC1090
  . "$DEPLOY_ENV_FILE"
  set +a
fi

if [ -z "${STORAGE_CLASS:-}" ]; then
  EXISTING_STORAGE_CLASS="$(kubectl -n research-system get configmap research-platform-config -o jsonpath='{.data.STORAGE_CLASS}' 2>/dev/null || true)"
  STORAGE_CLASS="${EXISTING_STORAGE_CLASS:-rook-ceph-block}"
fi
if [ -z "${SHARED_STORAGE_CLASS:-}" ]; then
  EXISTING_SHARED_STORAGE_CLASS="$(kubectl -n research-system get configmap research-platform-config -o jsonpath='{.data.SHARED_STORAGE_CLASS}' 2>/dev/null || true)"
  SHARED_STORAGE_CLASS="${EXISTING_SHARED_STORAGE_CLASS:-rook-cephfs}"
fi
POSTGRES_STORAGE_CLASS="${POSTGRES_STORAGE_CLASS:-$STORAGE_CLASS}"

if [ -z "$STORAGE_CLASS" ] || [ -z "$SHARED_STORAGE_CLASS" ] || [ -z "$POSTGRES_STORAGE_CLASS" ]; then
  echo "ERROR: storage class variables must not be empty" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

render() {
  local src="$1" dst="$2"
  sed \
    -e "s|__STORAGE_CLASS__|${STORAGE_CLASS}|g" \
    -e "s|__SHARED_STORAGE_CLASS__|${SHARED_STORAGE_CLASS}|g" \
    -e "s|__POSTGRES_STORAGE_CLASS__|${POSTGRES_STORAGE_CLASS}|g" \
    "$src" > "$dst"
}

echo "==> storage classes: STORAGE_CLASS=${STORAGE_CLASS} SHARED_STORAGE_CLASS=${SHARED_STORAGE_CLASS} POSTGRES_STORAGE_CLASS=${POSTGRES_STORAGE_CLASS}"

echo "==> applying manifests"
kubectl apply -f "$ROOT/deploy/00-namespace-rbac.yaml"

if kubectl -n research-system get secret research-db >/dev/null 2>&1; then
  echo "==> secret/research-db already exists, keep existing"
else
  kubectl apply -f "$ROOT/deploy/01-postgres-secret.yaml"
fi

if kubectl -n research-system get pvc postgres-data >/dev/null 2>&1; then
  echo "==> pvc/postgres-data already exists, skip creating (storageClassName is immutable)"
else
  render "$ROOT/deploy/01-postgres-pvc.yaml" "$TMP_DIR/01-postgres-pvc.yaml"
  kubectl apply -f "$TMP_DIR/01-postgres-pvc.yaml"
fi

kubectl apply -f "$ROOT/deploy/01-postgres.yaml"

if kubectl -n research-system get secret research-platform-secrets >/dev/null 2>&1; then
  echo "==> secret/research-platform-secrets already exists, keep existing"
else
  kubectl apply -f "$ROOT/deploy/02-secrets.yaml"
fi

render "$ROOT/deploy/02-config.yaml" "$TMP_DIR/02-config.yaml"
kubectl apply -f "$TMP_DIR/02-config.yaml"

REGISTRY_AUTHFILE="${REGISTRY_AUTHFILE:-/root/.docker/config.json}"
if [ -f "$REGISTRY_AUTHFILE" ]; then
  echo "==> applying registry auth secret"
  kubectl -n research-system create secret generic research-registry-auth \
    --from-file=config.json="$REGISTRY_AUTHFILE" \
    --dry-run=client -o yaml | kubectl apply -f -
else
  echo "WARN: $REGISTRY_AUTHFILE not found, skip research-registry-auth secret; custom image builds may fail without registry credentials"
fi

NODE_IP="$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')"
if [ -n "$NODE_IP" ]; then
  echo "==> public host: $NODE_IP"
  kubectl -n research-system patch configmap research-platform-config --type merge \
    -p "{\"data\":{\"PUBLIC_HOST\":\"$NODE_IP\",\"CUSTOM_IMAGE_REGISTRY_ALIAS_IP\":\"$NODE_IP\"}}"
fi

kubectl apply -f "$ROOT/deploy/03-backend.yaml"
kubectl -n research-system rollout restart deployment/research-platform
kubectl -n research-system rollout status deployment/postgres --timeout=300s
kubectl -n research-system rollout status deployment/research-platform --timeout=300s

echo
kubectl -n research-system get pods,svc
echo
echo "平台访问地址: http://${NODE_IP:-<node-ip>}:30080"
echo "默认平台管理员: admin / Admin@12345 （请登录后立即修改，并同步更新 Secret）"
