.PHONY: up down migrate seed test test-short build check-layers swagger

up:        ## build and start db, migrations, and the API
	docker compose up --build -d

down:      ## stop everything (add -v manually to also drop the database volume)
	docker compose down

migrate:   ## re-run migrations as the owner role
	docker compose run --rm migrate

seed:      ## create dev tenants A/B/C + users and print bearer tokens (needs `make up`)
	@set -a; . ./.env; set +a; \
	SEED_DATABASE_URL="postgres://search_owner:$$OWNER_PASSWORD@localhost:$${DB_PORT:-5433}/search?sslmode=disable" \
	go run ./cmd/seed

build:
	go build -o bin/api ./cmd/api

test:      ## unit + integration tests (integration needs Docker)
	go test ./...

check-layers: ## fail if a layer imports something it must not, or a project import is aliased
	./scripts/check_layers.sh

test-short: ## unit tests only
	go test -short ./...

SWAG_VERSION := v1.16.6
swagger:   ## regenerate docs/swagger from the swag annotations (commit the result)
	go run github.com/swaggo/swag/cmd/swag@$(SWAG_VERSION) init -g cmd/api/main.go -o docs/swagger --parseInternal
