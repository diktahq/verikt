# Capabilities Matrix

> Everything verikt can compose into a Go service: **4 architectures** and **65 capabilities**.
>
> Depth differs per language. See the [language support matrix](language-support.md) for what
> each language gets per command.

verikt scaffolds projects by combining an **architecture** with **capabilities**. Every row below maps to a template directory under `providers/golang/templates/` that `verikt new` and `verikt add` read at runtime. `TestCapabilitiesMatrixDocParity` in `providers/golang/matrix_parity_test.go` fails if this page and those directories disagree, so a capability listed here is one you can actually scaffold.

This page covers the Go provider only. The TypeScript provider ships its own, smaller set under `providers/typescript/templates/`.

## Architectures

| Architecture | Name | Structure | Best For |
|-------------|------|-----------|----------|
| `hexagonal` | Hexagonal (Ports & Adapters) | `domain/` → `port/` → `service/` → `adapter/` | Production APIs, microservices, domain-heavy services |
| `clean` | Clean Architecture | `internal/entity/` → `internal/usecase/` → `internal/interface/` → `internal/infrastructure/` | Teams that already work in Uncle Bob's layering |
| `layered` | Layered | `internal/handler/` → `internal/service/` → `internal/repository/` (+ `internal/model/`) | Conventional CRUD services |
| `flat` | Flat | Single package, `main.go` + `go.mod` | CLIs, scripts, prototypes, simple tools |

## Capabilities

### Transport

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `http-api` | Chi router, middleware chain, OpenAPI spec | RFC 7807 errors, pagination, structured responses |
| `grpc` | Protocol Buffers, buf tooling, interceptors | Unary/stream handlers, reflection for dev |
| `graphql` | gqlgen config, schema, resolver stub | Schema-first code generation |
| `kafka-consumer` | Consumer group, handler pattern | Consumer closed on shutdown, message routing |
| `nats` | NATS publisher and subscriber (`nats.go`) | Pub/sub, request-reply |
| `websocket` | WebSocket hub with connection management, `/ws` route | Same-origin upgrade, broadcast, per-connection deadlines outside the request timeout; requires `http-api` |
| `sse` | Server-Sent Events writer and handler, `/events` route | Server-to-client streaming outside the request timeout; requires `http-api` |
| `bff` | Backend-for-Frontend gateway with per-service HTTP clients, wired in bootstrap | Backends from `BFF_SERVICES`, endpoints from `Routes()`; requires `http-api` and `bootstrap` |
| `api-versioning` | URL prefix or header-based versioning | Context propagation, default version fallback |
| `timeout` | Timeout middleware for HTTP handlers | Context deadlines; requires `http-api` |

### Data

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `postgres` | pgx connection pool with a startup ping; Prisma or Drizzle client in TypeScript | Config-driven pool, closed on shutdown |
| `mysql` | database/sql pool with a startup ping; Prisma or Drizzle client in TypeScript | Config-driven pool, DSN from environment |
| `sqlite` | `modernc.org/sqlite` connection and repository | Pure Go, no CGO |
| `mongodb` | Official Go driver client, base repository | Repository per collection |
| `dynamodb` | AWS SDK v2 DynamoDB client and repository | Table-scoped repository |
| `redis` | go-redis client with a startup ping; ioredis singleton in TypeScript | Config-driven connection, closed on shutdown |
| `elasticsearch` | `go-elasticsearch` v8 client | Helpers to index, search and delete documents |
| `s3` | AWS SDK v2 S3 client with config | Object storage adapter |
| `migrations` | golang-migrate with SQL stubs | Up/down migrations, version tracking |
| `sqlc` | `sqlc.yaml`, `queries/`, `schema/` | SQL-first, generated type-safe Go; engine follows `postgres`/`mysql` |
| `squirrel` | Squirrel query builder adapter | Fluent query construction, no string concatenation |
| `uuid` | UUIDv7 (time-sortable) ID type | B-tree friendly, no index fragmentation, timestamp extractable |
| `repository` | Generic repository interfaces (Go generics), no implementation | `Repository[T, ID]` and `PaginatedRepository[T, ID]` |

### Resilience

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `circuit-breaker` | Circuit breaker for external calls | Closed/Open/Half-Open states, configurable thresholds |
| `retry` | Exponential backoff with jitter | Configurable attempts, max delay, retryable check |
| `idempotency` | Idempotency key middleware | SHA-256 key hashing, response caching, TTL |
| `bulkhead` | Semaphore-based concurrency limiter | Per-dependency load isolation |
| `graceful` | Standalone shutdown manager | For services without `platform`; conflicts with `platform` |
| `health` | `/healthz` and `/readyz` endpoints | Pluggable health checkers, dependency readiness |

### Patterns

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `ddd` | `AggregateRoot` and `DomainEvent` base types | Aggregates that record domain events |
| `cqrs` | Command bus + Query bus (generics) | Typed handlers, dispatch by name, separation of reads/writes |
| `event-bus` | In-process domain event pub/sub | Event type routing, synchronous dispatch, handler registration |
| `outbox` | Transactional outbox with relay | Batch processing, retry tracking, outbox SQL migration |
| `saga` | Saga orchestrator and step interface | Ordered steps with compensation on failure; requires `event-bus` |

### Security

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `auth-jwt` | JWKS-validating JWT middleware | Mounted on the routes you choose |
| `oauth2` | OAuth2 middleware, callback handler, token exchange | Authorization code flow and token introspection; requires `http-api` |
| `rate-limiting` | Token bucket limiter | Per-client-IP middleware you mount on a route group |
| `cors` | CORS middleware with defaults | Configurable origins, methods, headers, max-age |
| `validation` | go-playground/validator wrapper | Structured field errors, domain-friendly messages |
| `encryption` | AES-256-GCM `Encryptor` | At-rest encryption helpers |
| `multi-tenancy` | Tenant resolver, context helpers, HTTP middleware | Tenant ID carried in request context; requires `http-api` |
| `feature-flags` | `Evaluator` interface with a local, config-backed implementation | Boolean flags from an in-memory map |

### Observability

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `observability` | Prometheus metrics | Request and error counters, duration histogram, `promhttp` handler to mount |
| `request-id` | Request ID middleware | Extract or generate UUID, context propagation, response header |
| `audit-log` | Structured audit trail | Actor/action/resource logging, slog backend |

### Frontend

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `templ` | templ layout, page, and component stubs | Type-safe server-rendered HTML; requires `http-api` |
| `htmx` | HTMX handler and partial example | Hypermedia partials; requires `http-api` and `templ` |
| `static-assets` | `embed.FS` static file handler, `static/` directory next to the HTTP handler | Long-lived `Cache-Control` headers; requires `http-api` |

### Infrastructure

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `platform` | Config, lifecycle, logging, OTel, PII redaction | Layered config (defaults → file → env), `slog` structured logging, OTLP export, graceful shutdown |
| `bootstrap` | Thin `main.go` + `internal/bootstrap/` wiring | Composition root, testable dependency injection |
| `docker` | `Dockerfile`, `docker-compose.yml`, `.dockerignore`, `.env.example` | Container image and local dev with service dependencies |
| `devcontainer` | `.devcontainer/devcontainer.json` and `Dockerfile` | VS Code Go tooling preconfigured |
| `makefile` | `Makefile` | `build`, `test`, `lint`, `run`, `docker-build`, `clean`, `help` targets |
| `worker` | Background job processor | Worker pool, graceful shutdown, error collection |
| `scheduler` | Interval-based periodic tasks | Interval-based execution, context cancellation |
| `http-client` | Outbound HTTP with retry and timeout | Opt-in circuit breaker (`WithCircuitBreaker`) |
| `email-gateway` | Email adapter | Provider abstraction, adapter pattern |

### Quality

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `testing` | Test helpers, example tests | Helpers (Ptr, MustJSON, FixedTime), example service test file |
| `linting` | `.golangci.yaml` config | Curated linter set for production Go |
| `pre-commit` | `.pre-commit-config.yaml` with an empty hook list | Add the hooks you want |
| `ci-github` | Issue/PR templates | Standardized GitHub workflows |
| `ci-gitlab` | `.gitlab-ci.yml` | Lint, test and build stages, plus docker when selected; conflicts with `ci-github` |
| `ci-bitbucket` | `bitbucket-pipelines.yml` | Bitbucket Pipelines CI |

### Cross-cutting

| Capability | What You Get | Key Patterns |
|-----------|-------------|--------------|
| `i18n` | Message catalogs (YAML), locale middleware | Context propagation, fallback locale |
| `mailpit` | Local SMTP testing, Docker service | Web UI on :8025, docker-compose integration |

## Dependency & Suggestion Rules

Capabilities can declare relationships:

| Field | Meaning | Example |
|-------|---------|---------|
| `requires` | Must be selected together | `bootstrap` requires `platform` |
| `suggests` | Recommended but optional | `http-api` suggests `rate-limiting` |
| `conflicts` | Warns if both selected (asks if intentional) | *(soft warning, not a blocker)* |

### Smart Suggestions

When you select capabilities, verikt suggests what you might be missing. The suggestions come from each capability's `suggests` list in its `capability.yaml`; this table summarizes the Go provider's:

| If you select... | verikt suggests... | Why |
|-----------------|--------------------|----|
| `http-api`, `grpc`, `kafka-consumer` | `platform`, `health`, `observability`, `linting` | Config, logging and shutdown; health probes; metrics |
| `platform` | `bootstrap` | Testable wiring with thin main.go |
| `http-api` | `rate-limiting`, `auth-jwt`, `cors`, `request-id`, `testing`, `docker` | API security, request correlation, and an app container |
| `grpc` | `docker` | Builds and runs the service in a container |
| `postgres`, `mysql` | `docker`, `migrations`, `uuid` | Local database container, schema management, time-sorted IDs |
| `redis`, `mongodb`, `kafka-consumer`, `mailpit` | `docker` | A local container for the dependency |
| `event-bus` | `outbox` | Reliable event publishing |
| `http-client` | `circuit-breaker`, `retry` | Resilient external calls |

### Capability Warnings

After suggestions, verikt warns about capability combinations that often cause issues in production:

| If you have... | But missing... | Warning |
|---------------|---------------|---------|
| `postgres` or `mysql` | `uuid` | UUIDv4 causes index fragmentation — use UUIDv7 |
| `http-api` | `health` | Production APIs need `/healthz` and `/readyz` endpoints |
| `http-api` | `cors` | Browser-facing APIs require CORS headers |
| `http-api` | `observability` or `request-id` | Without request IDs you cannot follow one request through the logs |
| `event-bus` | `outbox` | Events can be lost without transactional outbox |
| `http-client` | `circuit-breaker` or `retry` | External calls need resilience patterns |
| `kafka-consumer` or `grpc` | `health` | Consumers/services need health checks for readiness probes |

Warnings are advisory — they don't block scaffolding.

## Anti-Pattern Detection

`verikt check` detects anti-patterns across three categories:

### Code Anti-Patterns

| Detector | Severity | What It Catches |
|----------|----------|----------------|
| `global_mutable_state` | warning | Package-level vars with mutable types (maps, slices, pointers) |
| `init_abuse` | warning | `init()` with 5+ statements or heavy I/O |
| `naked_goroutine` | warning | Bare `go` statements — an unrecovered panic in the body crashes the process |
| `nil_map_write` | error | Write to a map declared but never allocated — writing to a nil map panics |
| `type_assertion_without_ok` | warning | `x.(T)` without the comma-ok form — panics if the type differs |
| `swallowed_error` | error | `if err != nil {}` or `if err != nil { return nil }` |
| `uuid_v4_as_key` | info | `uuid.New()` for DB keys — suggests UUIDv7 |

### Architecture Anti-Patterns

| Detector | Severity | What It Catches |
|----------|----------|----------------|
| `fat_handler` | warning | HTTP handlers with 40+ statements |
| `god_package` | warning | Packages with 30+ exported symbols |
| `domain_imports_adapter` | error | Domain/core/port packages importing adapters |
| `mvc_in_hexagonal` | warning | `models/`, `controllers/`, `views/` in hexagonal projects |

### Security Anti-Patterns

| Detector | Severity | What It Catches |
|----------|----------|----------------|
| `sql_concatenation` | warning | String concatenation with SQL keywords, in a file that shows evidence of SQL |
| `context_background_in_handler` | warning | `context.Background()` passed to a call while a request context is in scope (a named `*http.Request` or `context.Context` parameter), in any package |

## Design Patterns by Category

| Category | Pattern | Capability |
|----------|---------|------------|
| **Architecture** | Hexagonal / Ports & Adapters | Architecture layer |
| | Composition Root / Bootstrap | `bootstrap` |
| | CQRS (Command/Query Separation) | `cqrs` |
| | Transactional Outbox | `outbox` |
| **Data** | Generic Repository (generics) | `repository` |
| | UUIDv7 (time-sortable IDs) | `uuid` |
| | Database Migrations | `migrations` |
| **Resilience** | Circuit Breaker | `circuit-breaker` |
| | Retry with Exponential Backoff | `retry` |
| | Idempotency Keys | `idempotency` |
| **Events** | Domain Event Bus (pub/sub) | `event-bus` |
| | Reliable Event Publishing | `outbox` |
| **HTTP** | RFC 7807 Problem Detail | `http-api` |
| | Chain of Responsibility (middleware) | `http-api` |
| | CORS | `cors` |
| | Request Validation | `validation` |
| | API Versioning | `api-versioning` |
| **Observability** | Structured Logging (`slog`) | `platform` |
| | Distributed Tracing (OTel SDK, OTLP export) | `platform` (started by `bootstrap`) |
| | Prometheus Metrics | `observability` |
| | Request ID Propagation | `request-id` |
| | Audit Trail | `audit-log` |
| | PII Redaction | `platform` |
| **Lifecycle** | Graceful Shutdown | `platform` |
| | Background Workers | `worker` |
| | Scheduled Tasks | `scheduler` |
| **Security** | JWT Authentication | `auth-jwt` |
| | Rate Limiting | `rate-limiting` |
| | Health/Readiness Probes | `health` |
| **Realtime** | WebSocket Hub | `websocket` |

## Language & Framework Specifics

| Aspect | Choice | Notes |
|--------|--------|-------|
| Language | Go 1.23+ | Modules, generics available |
| HTTP Router | Chi v5 | Lightweight, stdlib-compatible |
| Logging | `log/slog` | Stdlib structured logging |
| Tracing | OpenTelemetry | OTLP/gRPC export |
| Metrics | Prometheus | `promhttp` handler |
| Config | `go.yaml.in/yaml/v3` + stdlib | Defaults in code, then YAML file, then environment |
| Lifecycle | `golang.org/x/sync/errgroup` | Concurrent component management |
| PostgreSQL | pgx v5 | Native driver, connection pooling |
| MySQL | `go-sql-driver/mysql` | Standard `database/sql` |
| Migrations | golang-migrate | File-based SQL migrations |
| Validation | go-playground/validator | Struct tag validation |
| Protobuf | `buf` | Modern protobuf tooling |
| IDs | UUIDv7 (RFC 9562) | Time-sortable, zero-dependency |

### Configuration

The `platform` capability generates a loader with three sources, each overriding
the last: defaults in `config.Default()`, then the YAML file, then the
environment. Defaults are established in Go before the file is read, so a value
the file sets is never overwritten by a default it did not ask for.

Credentials have no YAML key at all. `MySQLConfig.DSN`, `PostgresConfig.URL` and
`RedisConfig.Password` are tagged `yaml:"-"`, and the decoder runs with
`KnownFields(true)`, so writing a secret into the committed config file is
rejected with the offending line rather than accepted quietly:

```
$ my-service --config bad.yaml
parse bad.yaml: yaml: unmarshal errors:
  line 2: field url not found in type config.PostgresConfig
```

Set them through the environment instead — `MYSQL_DSN`, `POSTGRES_URL`,
`REDIS_PASSWORD`. Every other field has an environment variable too
(`APP_ENVIRONMENT`, `LOG_LEVEL`, `HTTP_PORT`, `KAFKA_BROKERS`, …), listed at the
bottom of the generated `config.yaml.example`.

No dependency is added for this: each variable is read explicitly with
`os.LookupEnv`, so only variables that are actually set are applied. Struct-tag
libraries that carry defaults apply them on *every* parse, which overwrites
whatever the file legitimately set — silently ignoring the config file for any
field with a default.

## Example Compositions

```bash
# Full production API
verikt new my-api --arch hexagonal \
  --cap platform,bootstrap,http-api,postgres,uuid,migrations,auth-jwt,rate-limiting,cors,health,observability,request-id,docker,linting

# gRPC microservice
verikt new my-grpc --arch hexagonal \
  --cap platform,bootstrap,grpc,redis,docker,linting,health,observability

# Event-driven worker
verikt new my-worker --arch hexagonal \
  --cap platform,bootstrap,kafka-consumer,postgres,event-bus,outbox,worker,docker

# CQRS service
verikt new my-cqrs --arch hexagonal \
  --cap platform,bootstrap,http-api,postgres,uuid,cqrs,event-bus,outbox,repository,docker

# Simple CLI tool
verikt new my-cli --arch flat
```
