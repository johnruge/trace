export TEST_DATABASE_ADMIN_URL := postgres://postgres:test-only@127.0.0.1:55432/postgres?sslmode=disable
export TEST_REQUIRE_DB := 1
GITLEAKS := zricethezav/gitleaks:v8.30.1

.PHONY: setup up report score test test-go test-web test-db test-backup test-deploy check fmt lint vuln secrets web images

setup:   ## create .env
	./scripts/setup.sh
up:      ## run everything at http://localhost:8080
	docker compose up --build

report:  ## rewrite docs/move-report.md after changing the price move rules or questions
	go test ./internal/stockpack/moves -run TestReport -count=1 -update

score:   ## count right answers of a running copy: make score URL=http://localhost:8080
	go run ./cmd/score $(or $(URL),http://localhost:8080)

test: test-go test-web ## never contacts the real SEC
test-db:
	docker compose -f compose.test.yaml up -d --wait
	@# A real site allows the app 20 connections. The tests start many copies at once.
	docker compose -f compose.test.yaml exec -T db psql -qU postgres -c 'ALTER ROLE trace_app CONNECTION LIMIT 150'
test-go: test-db
	go test -race ./...
test-web:
	cd web && npm test
test-backup: ## back up and restore a throwaway copy
	./scripts/backup-test.sh
test-deploy: ## deploy good and broken versions of a throwaway copy
	./scripts/deploy-test.sh

check: fmt lint vuln secrets test test-backup test-deploy web images ## everything CI runs; try `make -j4 check`
fmt:
	@test -z "$$(gofmt -l cmd internal migrations)" || { echo "run: gofmt -w cmd internal migrations"; exit 1; }
lint:
	go vet ./...
	go mod tidy -diff
	cd web && npm run typecheck
vuln:
	# Build the scanner with this project's Go, or it can't read our code.
	GOTOOLCHAIN=$$(go env GOVERSION) go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd web && npm audit
secrets:
	@# gitleaks reports success when it can't read the repository, so check that it did.
	@out=$$(docker run --rm -v "$(CURDIR):/repo:ro" $(GITLEAKS) git /repo --redact --no-banner --no-color 2>&1) \
		|| { echo "$$out"; exit 1; }; echo "$$out"; \
	if echo "$$out" | grep -qE ' ERR | 0 commits scanned'; then echo "the secret scan did not run properly"; exit 1; fi
web:
	cd web && npm run build && npm run build-demo
images:
	docker build --quiet --target server .
	docker build --quiet -f web/Dockerfile .
