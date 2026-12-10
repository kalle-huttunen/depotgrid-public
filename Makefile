SHELL := /bin/bash
TOOLCHAIN_BIN := $(CURDIR)/.local-cluster/gomodcache/golang.org/toolchain@v0.0.1-go1.26.12.linux-amd64/bin
export PATH := $(CURDIR)/bin:$(TOOLCHAIN_BIN):$(HOME)/.local/go/bin:$(HOME)/.local/bin:$(PATH)
export GOMODCACHE := $(CURDIR)/.local-cluster/gomodcache
export GOCACHE := /tmp/depotgrid-gocache

.PHONY: up down compose-up compose-down bootstrap-tools proto lint test test-integration seed \
        drill-bluegreen drill-bad-canary drill-flash-sale drill-policy-gate drill-key-and-dlq

bootstrap-tools:
	./scripts/bootstrap-tools.sh

proto:
	buf lint
	@if git rev-parse --verify HEAD~1 >/dev/null 2>&1 && git cat-file -e HEAD:proto/depotgrid/v1/catalog.proto 2>/dev/null; then \
		buf breaking --against '.git#branch=main,subdir=proto' --path proto || true; \
	fi
	buf generate

lint:
	./scripts/check-file-size.sh
	go run ./cmd/sql-expand-lint -expand-dir migrations/expand -go-dir services
	go vet ./...
	golangci-lint run ./...
	buf lint
	cd web && npm run lint
	tofu -chdir=infra/opentofu fmt -check
	@if [[ -d infra/opentofu/.terraform ]]; then tofu -chdir=infra/opentofu validate; fi
	@mkdir -p $(CURDIR)/.local-cluster/kubeconform-schemas
	kubectl kustomize gitops/clusters/k3d-local | kubeconform -cache $(CURDIR)/.local-cluster/kubeconform-schemas -skip CustomResourceDefinition,Rollout,AnalysisTemplate,EnvoyProxy,GatewayClass,Gateway,HTTPRoute,BackendTrafficPolicy,ScaledObject,ClusterPolicy -strict -summary
	kubectl kustomize gitops/clusters/prod-reference | kubeconform -cache $(CURDIR)/.local-cluster/kubeconform-schemas -skip CustomResourceDefinition,Rollout,AnalysisTemplate,EnvoyProxy,GatewayClass,Gateway,HTTPRoute,BackendTrafficPolicy,ScaledObject,ClusterPolicy -strict -summary
	kubectl kustomize gitops/platform/observability | kubeconform -cache $(CURDIR)/.local-cluster/kubeconform-schemas -strict -summary
	kyverno apply gitops/platform/kyverno-policies.yaml --resource gitops/apps/base/

test:
	go test -race -short ./pkg/... ./cmd/... ./services/...
	@if [[ -f web/package.json ]]; then cd web && npm test; fi

test-integration:
	go test -race -count=1 ./pkg/... ./cmd/... ./services/...

seed:
	go run ./cmd/seed

compose-up:
	docker compose up -d --build
	./scripts/compose-init.sh

compose-down:
	docker compose down -v

up: bootstrap-tools
	./scripts/k3d-up.sh

down:
	@if command -v k3d >/dev/null 2>&1; then k3d cluster delete depotgrid-local || true; fi
	@docker rm -f depotgrid-registry >/dev/null 2>&1 || true

drill-bluegreen:
	./scenarios/drill-bluegreen.sh

drill-bad-canary:
	./scenarios/drill-bad-canary.sh

drill-flash-sale:
	./scenarios/drill-flash-sale.sh

drill-policy-gate:
	./scenarios/drill-policy-gate.sh

drill-key-and-dlq:
	./scenarios/drill-key-and-dlq.sh
