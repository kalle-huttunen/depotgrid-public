#!/usr/bin/env bash
# drill-policy-gate.sh: Runbook 04 automated verification
# Proves Kyverno Enforce admission policies block unsigned images, :latest tags,
# root containers, and pods missing memory limits or health probes at the K8s API boundary.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
export PATH="$REPO_ROOT/bin:$HOME/.local/go/bin:$HOME/.local/bin:$PATH"
cd "$REPO_ROOT"

assert_rejected() {
  local case_name="$1"
  local manifest="$2"
  local out
  if out="$(printf "%s\n" "$manifest" | kubectl apply --dry-run=server -f - 2>&1)"; then
    echo "ERROR: Kyverno unexpectedly admitted non-compliant workload: ${case_name}" >&2
    exit 1
  fi
  if ! grep -Eqi 'kyverno|admission webhook' <<<"$out"; then
    echo "ERROR: kubectl failed without Kyverno admission rejection (${case_name}): ${out}" >&2
    exit 1
  fi
  echo "[drill-policy-gate] rejected by Kyverno admission webhook: ${case_name}"
}

echo "[drill-policy-gate] 1/4 testing mutable :latest tag rejection..."
assert_rejected "mutable :latest tag" '
apiVersion: v1
kind: Pod
metadata:
  name: rogue-latest
  namespace: depotgrid
  labels:
    app.kubernetes.io/part-of: depotgrid-app
    depotgrid.io/workload-kind: service
spec:
  containers:
    - name: server
      image: localhost:8550/depotgrid/web-bff:latest
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        readOnlyRootFilesystem: true
        allowPrivilegeEscalation: false
      resources:
        requests: { cpu: 10m, memory: 16Mi }
        limits: { memory: 32Mi }
      livenessProbe: { httpGet: { path: /health/live, port: 8080 } }
      readinessProbe: { httpGet: { path: /health/ready, port: 8080 } }
'

echo "[drill-policy-gate] 2/4 testing root UID 0 rejection..."
VALID_WEB_IMAGE="$(kubectl get rollout web-bff -n depotgrid -o jsonpath='{.spec.template.spec.containers[0].image}')"
assert_rejected "root UID 0 container" "
apiVersion: v1
kind: Pod
metadata:
  name: rogue-root
  namespace: depotgrid
  labels:
    app.kubernetes.io/part-of: depotgrid-app
    depotgrid.io/workload-kind: service
spec:
  containers:
    - name: server
      image: ${VALID_WEB_IMAGE}
      securityContext:
        runAsNonRoot: false
        runAsUser: 0
        readOnlyRootFilesystem: true
        allowPrivilegeEscalation: false
      resources:
        requests: { cpu: 10m, memory: 16Mi }
        limits: { memory: 32Mi }
      livenessProbe: { httpGet: { path: /health/live, port: 8080 } }
      readinessProbe: { httpGet: { path: /health/ready, port: 8080 } }
"

echo "[drill-policy-gate] 3/4 testing missing probes and memory limits rejection..."
assert_rejected "missing memory limits and probes" "
apiVersion: v1
kind: Pod
metadata:
  name: rogue-limitless
  namespace: depotgrid
  labels:
    app.kubernetes.io/part-of: depotgrid-app
    depotgrid.io/workload-kind: service
spec:
  containers:
    - name: server
      image: ${VALID_WEB_IMAGE}
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        readOnlyRootFilesystem: true
        allowPrivilegeEscalation: false
"

echo "[drill-policy-gate] 4/4 testing unsigned container digest rejection (Cosign verifyImages)..."
docker pull busybox:1.36.1 >/dev/null
docker tag busybox:1.36.1 localhost:8550/depotgrid/unsigned-probe:v0.0.1
docker push localhost:8550/depotgrid/unsigned-probe:v0.0.1 >/dev/null
UNSIGNED_REF="$(docker inspect --format='{{index .RepoDigests 0}}' localhost:8550/depotgrid/unsigned-probe:v0.0.1)"
UNSIGNED_DIGEST="${UNSIGNED_REF#*@}"

assert_rejected "unsigned OCI digest (${UNSIGNED_DIGEST})" "
apiVersion: v1
kind: Pod
metadata:
  name: rogue-unsigned
  namespace: depotgrid
  labels:
    app.kubernetes.io/part-of: depotgrid-app
    depotgrid.io/workload-kind: service
spec:
  containers:
    - name: server
      image: localhost:8550/depotgrid/unsigned-probe@${UNSIGNED_DIGEST}
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        readOnlyRootFilesystem: true
        allowPrivilegeEscalation: false
      resources:
        requests: { cpu: 10m, memory: 16Mi }
        limits: { memory: 32Mi }
      livenessProbe: { httpGet: { path: /health/live, port: 8080 } }
      readinessProbe: { httpGet: { path: /health/ready, port: 8080 } }
"

echo "[drill-policy-gate] 5/5 testing unlabeled rogue pod bypass prevention..."
assert_rejected "unlabeled rogue pod" '
apiVersion: v1
kind: Pod
metadata:
  name: rogue-unlabeled
  namespace: depotgrid
spec:
  containers:
    - name: shell
      image: busybox:1.36.1
'

echo "PASS: drill-policy-gate verified Kyverno blocked all 5 supply-chain, runtime, and label-omission violations"
