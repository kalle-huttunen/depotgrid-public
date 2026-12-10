#!/usr/bin/env bash
# k3d-up.sh: single-command local Kubernetes bootstrap (make up)
# Boots k3d + local OCI registry, Flux pull-GitOps, Envoy Gateway, Argo Rollouts,
# KEDA, Kyverno (with live Cosign image signature enforcement), OTel/Prometheus/Tempo/Grafana,
# builds & signs distroless @sha256 images, reconciles via Flux, and seeds the depot.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
TOOLCHAIN_BIN="$REPO_ROOT/.local-cluster/gomodcache/golang.org/toolchain@v0.0.1-go1.26.12.linux-amd64/bin"
export PATH="$REPO_ROOT/bin:$TOOLCHAIN_BIN:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
export GOMODCACHE="$REPO_ROOT/.local-cluster/gomodcache"
export GOCACHE="/tmp/depotgrid-gocache"

cd "$REPO_ROOT"
mkdir -p .local-cluster bin

echo "[k3d-up] building depotctl CLI..."
go build -trimpath -o "$REPO_ROOT/bin/depotctl" ./cmd/depotctl

if ! k3d cluster list | grep -q '^depotgrid-local '; then
  echo "[k3d-up] creating k3d cluster depotgrid-local with local OCI registry on 127.0.0.1:8550..."
  k3d cluster create --config infra/k3d/k3d-config.yaml
else
  echo "[k3d-up] reusing existing k3d cluster depotgrid-local..."
  k3d kubeconfig merge depotgrid-local --kubeconfig-switch-context >/dev/null
fi

kubectl wait --for=condition=Ready node --all --timeout=90s >/dev/null

echo "[k3d-up] installing Flux pull-GitOps controllers (source + kustomize)..."
if ! kubectl get ns flux-system >/dev/null 2>&1; then
  flux install --components=source-controller,kustomize-controller >/dev/null
fi
mkdir -p .local-cluster/git-server-build
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o .local-cluster/git-server-build/git-http-server ./cmd/git-http-server
cat <<'EOF' > .local-cluster/git-server-build/Dockerfile
FROM alpine/git:v2.54.1
RUN if [ ! -x /usr/libexec/git-core/git-http-backend ]; then apk add --no-cache git-daemon; fi
COPY git-http-server /usr/local/bin/git-http-server
ENTRYPOINT ["/usr/local/bin/git-http-server"]
EOF
docker build -t localhost:8550/depotgrid/git-server:v1.1.0 .local-cluster/git-server-build >/dev/null
docker push localhost:8550/depotgrid/git-server:v1.1.0 >/dev/null
kubectl apply -f infra/k3d/git-server.yaml >/dev/null
kubectl rollout status deploy/git-server -n flux-system --timeout=90s >/dev/null

echo "[k3d-up] installing Envoy Gateway (Kubernetes Gateway API v1.2.4)..."
if ! kubectl get ns envoy-gateway-system >/dev/null 2>&1; then
  kubectl apply --server-side -f https://github.com/envoyproxy/gateway/releases/download/v1.2.4/install.yaml >/dev/null
fi
kubectl rollout status deploy/envoy-gateway -n envoy-gateway-system --timeout=180s >/dev/null

echo "[k3d-up] installing Argo Rollouts v1.7.2 + Gateway API traffic-router plugin..."
if ! kubectl get ns argo-rollouts >/dev/null 2>&1; then
  kubectl create namespace argo-rollouts >/dev/null
  kubectl apply -n argo-rollouts -f https://github.com/argoproj/argo-rollouts/releases/download/v1.7.2/install.yaml >/dev/null
fi
cat <<'EOF' | kubectl apply -f - >/dev/null
apiVersion: v1
kind: ConfigMap
metadata:
  name: argo-rollouts-config
  namespace: argo-rollouts
data:
  trafficRouterPlugins: |-
    - name: "argoproj-labs/gatewayAPI"
      location: "https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/releases/download/v0.4.0/gatewayapi-plugin-linux-amd64"
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: argo-rollouts-gatewayapi-routes
rules:
  - apiGroups: ["gateway.networking.k8s.io"]
    resources: ["httproutes", "gateways"]
    verbs: ["get", "list", "watch", "update", "patch"]
  - apiGroups: [""]
    resources: ["configmaps"]
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: argo-rollouts-gatewayapi-routes
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: argo-rollouts-gatewayapi-routes
subjects:
  - kind: ServiceAccount
    name: argo-rollouts
    namespace: argo-rollouts
EOF
kubectl rollout status deploy/argo-rollouts -n argo-rollouts --timeout=180s >/dev/null

echo "[k3d-up] installing KEDA v2.16.0 event-driven autoscaler..."
if ! kubectl get ns keda >/dev/null 2>&1; then
  kubectl apply --server-side -f https://github.com/kedacore/keda/releases/download/v2.16.0/keda-2.16.0.yaml >/dev/null
fi
kubectl rollout status deploy/keda-operator -n keda --timeout=180s >/dev/null

echo "[k3d-up] installing Kyverno v1.13.0 admission controller..."
if ! kubectl get ns kyverno >/dev/null 2>&1; then
  kubectl create -f https://github.com/kyverno/kyverno/releases/download/v1.13.0/install.yaml >/dev/null
fi
if ! kubectl get deploy kyverno-admission-controller -n kyverno -o jsonpath='{.spec.template.spec.containers[0].args[*]}' | grep -q 'allowInsecureRegistry'; then
  kubectl patch deploy kyverno-admission-controller -n kyverno --type='json' -p='[
    {"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--allowInsecureRegistry=true"}
  ]' >/dev/null
fi
# Add localhost:8550 -> depotgrid-registry:5000 forwarder sidecar inside Kyverno admission pod
# so in-cluster verifyImages validates localhost:8550/depotgrid/* Cosign signatures directly.
if ! kubectl get deploy kyverno-admission-controller -n kyverno -o jsonpath='{.spec.template.spec.containers[*].name}' | grep -q 'reg-proxy'; then
  kubectl patch deploy kyverno-admission-controller -n kyverno --type='json' -p='[
    {"op":"add","path":"/spec/template/spec/containers/-","value":{
      "name":"reg-proxy",
      "image":"alpine/socat:1.8.0.1",
      "args":["tcp-listen:8550,fork,reuseaddr","tcp-connect:depotgrid-registry:5000"],
      "resources":{"requests":{"cpu":"5m","memory":"8Mi"},"limits":{"cpu":"50m","memory":"24Mi"}}
    }}
  ]' >/dev/null
fi
kubectl rollout status deploy/kyverno-admission-controller -n kyverno --timeout=180s >/dev/null

./scripts/local-cosign-sign.sh --ensure-key-only
kubectl apply -f gitops/platform/kyverno-policies.yaml >/dev/null

PUB_KEY_CONTENT="$(sed 's/^/                      /' .local-cluster/cosign.pub)"
cat <<EOF | kubectl apply -f - >/dev/null
apiVersion: kyverno.io/v1
kind: ClusterPolicy
metadata:
  name: verify-depotgrid-cosign-signatures
spec:
  validationFailureAction: Enforce
  background: false
  webhookTimeoutSeconds: 15
  rules:
    - name: verify-local-cosign-key
      match:
        any:
          - resources:
              kinds:
                - Pod
              namespaces:
                - depotgrid
      verifyImages:
        - imageReferences:
            - "localhost:8550/depotgrid/*"
          mutateDigest: false
          verifyDigest: true
          required: true
          attestors:
            - entries:
                - keys:
                    publicKeys: |-
${PUB_KEY_CONTENT}
                    rekor:
                      ignoreTlog: true
                      url: https://rekor.sigstore.dev
                    ctlog:
                      ignoreSCT: true
EOF

echo "[k3d-up] generating ephemeral runtime database and object-store secrets (out-of-band from Git)..."
kubectl create namespace depotgrid --dry-run=client -o yaml | kubectl apply -f - >/dev/null
PG_PASS="$(head -c 18 /dev/urandom | od -An -tx1 | tr -d ' \n')"
MINIO_PASS="$(head -c 18 /dev/urandom | od -An -tx1 | tr -d ' \n')"
OP_CODE="$(head -c 18 /dev/urandom | od -An -tx1 | tr -d ' \n')"
if ! kubectl get secret depotgrid-runtime-secrets -n depotgrid >/dev/null 2>&1; then
  kubectl create secret generic depotgrid-runtime-secrets -n depotgrid \
    --from-literal=postgres-user="depotgrid" \
    --from-literal=postgres-password="${PG_PASS}" \
    --from-literal=database-url="postgres://depotgrid:${PG_PASS}@postgres.depotgrid.svc.cluster.local:5432/depotgrid?sslmode=disable" \
    --from-literal=minio-access-key="depotgrid_k3d" \
    --from-literal=minio-secret-key="${MINIO_PASS}" \
    --from-literal=operator-code="${OP_CODE}" >/dev/null
  mkdir -p .local-cluster
  printf "%s\n" "${OP_CODE}" > .local-cluster/operator.code
  chmod 600 .local-cluster/operator.code
else
  EXISTING_CODE="$(kubectl get secret depotgrid-runtime-secrets -n depotgrid -o jsonpath='{.data.operator-code}' 2>/dev/null | base64 -d || true)"
  if [[ -n "$EXISTING_CODE" ]]; then
    mkdir -p .local-cluster
    printf "%s\n" "${EXISTING_CODE}" > .local-cluster/operator.code
    chmod 600 .local-cluster/operator.code
  fi
fi

rm -rf .local-cluster/gitops-staging
for svc in catalog-pricing commerce-ledger depot-service web-bff; do
  echo "[k3d-up] building distroless image for ${svc}..."
  TAG="localhost:8550/depotgrid/${svc}:v1.1.0"
  docker build --build-arg "SERVICE_PATH=./services/${svc}/cmd/server" -t "$TAG" . >/dev/null
  docker push "$TAG" >/dev/null
  DIGEST_REF="$(docker inspect --format='{{index .RepoDigests 0}}' "$TAG")"
  DIGEST="${DIGEST_REF#*@}"
  ./scripts/local-cosign-sign.sh "localhost:8550/depotgrid/${svc}@${DIGEST}" "$svc"
  ./scripts/bump-gitops-digest.sh set-digest "$svc" "$DIGEST" --stage-only
done

echo "[k3d-up] wiring Flux GitRepository and pulling initial cluster state..."
./scripts/bump-gitops-digest.sh sync
kubectl apply -f gitops/platform/flux-sync.yaml >/dev/null
flux reconcile source git depotgrid -n flux-system >/dev/null
flux reconcile kustomization depotgrid-observability -n flux-system >/dev/null
flux reconcile kustomization depotgrid-apps -n flux-system >/dev/null

echo "[k3d-up] waiting for backing data stores in depotgrid..."
kubectl rollout status deploy/postgres deploy/redis deploy/nats deploy/minio -n depotgrid --timeout=180s >/dev/null

echo "[k3d-up] running expand SQL migrations and seeding fictional catalog + FastCDC build..."
PG_SECRET_PASS="$(kubectl get secret depotgrid-runtime-secrets -n depotgrid -o jsonpath='{.data.postgres-password}' | base64 -d)"
MINIO_AK="$(kubectl get secret depotgrid-runtime-secrets -n depotgrid -o jsonpath='{.data.minio-access-key}' | base64 -d)"
MINIO_SK="$(kubectl get secret depotgrid-runtime-secrets -n depotgrid -o jsonpath='{.data.minio-secret-key}' | base64 -d)"

kubectl port-forward -n depotgrid svc/postgres 15436:5432 >/dev/null 2>&1 &
PF_PID=$!
trap 'kill $PF_PID >/dev/null 2>&1 || true' EXIT
for _ in $(seq 1 20); do
  if (echo >/dev/tcp/127.0.0.1/15436) 2>/dev/null; then break; fi
  sleep 0.5
done

DATABASE_URL="postgres://depotgrid:${PG_SECRET_PASS}@127.0.0.1:15436/depotgrid?sslmode=disable" \
MINIO_ENDPOINT="127.0.0.1:8582" \
MINIO_PUBLIC_ENDPOINT="http://127.0.0.1:8582" \
MINIO_ACCESS_KEY="${MINIO_AK}" \
MINIO_SECRET_KEY="${MINIO_SK}" \
go run ./cmd/seed

kill "$PF_PID" >/dev/null 2>&1 || true
trap - EXIT

echo "[k3d-up] waiting for Rollouts and Envoy Gateway live listener (:8580)..."
kubectl rollout status deploy/catalog-pricing -n depotgrid --timeout=120s >/dev/null
kubectl argo rollouts status commerce-ledger -n depotgrid --timeout 180s >/dev/null
kubectl argo rollouts status depot-service -n depotgrid --timeout 180s >/dev/null
kubectl argo rollouts status web-bff -n depotgrid --timeout 180s >/dev/null

for _ in $(seq 1 45); do
  if curl -fsS http://127.0.0.1:8580/api/v1/games >/dev/null 2>&1; then
    break
  fi
  sleep 2
done
curl -fsS http://127.0.0.1:8580/api/v1/games >/dev/null

echo "========================================================================"
echo "DepotGrid k3d Cloud-Native Cluster Ready"
echo "  Live Storefront (Envoy Gateway):    http://127.0.0.1:8580"
echo "  Blue/Green Preview Listener:        http://127.0.0.1:8581"
echo "  Prometheus Multi-Window SLO UI:     http://127.0.0.1:8590"
echo "  Grafana + Tempo Trace Dashboards:   http://127.0.0.1:8591"
echo "========================================================================"
