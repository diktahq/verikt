# Capabilities Matrix

> Everything verikt can compose into a Go service: **4 architectures** and **65 capabilities**.
>
> Depth differs per language. See the [language support matrix](language-support.md) for what
> each language gets per command.

verikt scaffolds projects by combining an **architecture** with **capabilities**. Every row below maps to a template directory under `providers/golang/templates/` that `verikt new` and `verikt add` read at runtime. The capability tables are written from the `capability.yaml` in that directory with `mise run capability-docs`; `verikt`'s tests fail while they differ.

This page covers the Go provider only. The TypeScript provider ships its own, smaller set under `providers/typescript/templates/`.

## Architectures

| Architecture | Name | Structure | Best For |
|-------------|------|-----------|----------|
| `hexagonal` | Hexagonal (Ports & Adapters) | `domain/` → `port/` → `service/` → `adapter/` | Production APIs, microservices, domain-heavy services |
| `clean` | Clean Architecture | `internal/entity/` → `internal/usecase/` → `internal/interface/` → `internal/infrastructure/` | Teams that already work in Uncle Bob's layering |
| `layered` | Layered | `internal/handler/` → `internal/service/` → `internal/repository/` (+ `internal/model/`) | Conventional CRUD services |
| `flat` | Flat | Single package, `main.go` + `go.mod` | CLIs, scripts, prototypes, simple tools |

## Capabilities

<!-- generated from capability.yaml: change it there and run `mise run capability-docs` -->

### Platform

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `bootstrap` | Thin main.go, with all dependency wiring in internal/bootstrap | Testable dependency wiring with thin main.go |
| `platform` | Config loading, lifecycle management, structured logging with redaction, OpenTelemetry and live reload | Config, logging, and lifecycle management |

### Transport

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `api-versioning` | API versioning middleware, by URL prefix or header | APIs that must keep old clients working |
| `bff` | Backend-for-Frontend gateway that calls several backends at once and returns one response | One API per client, in front of several backends |
| `graphql` | GraphQL schema, resolver stub and gqlgen configuration | Client-facing APIs with complex querying needs, mobile apps |
| `grpc` | gRPC transport with buf tooling and interceptors | Internal microservice communication, streaming, high-performance RPC |
| `http-api` | HTTP API with Chi router, middleware, and OpenAPI spec | REST APIs, webhooks, web applications |
| `http-client` | HTTP client with retry and timeout, and an opt-in circuit breaker | Outbound HTTP calls to external services |
| `kafka-consumer` | Kafka consumer group with a handler per topic | Event-driven architectures, async message processing |
| `nats` | Core NATS messaging for pub/sub and request-reply | Lightweight messaging between services, when losing a message is acceptable |
| `sse` | Server-Sent Events, one-way streaming to the browser | Server-to-client streaming (live feeds, notifications) |
| `websocket` | WebSocket hub that keeps track of connections and broadcasts to them | Pushing live updates to every connected client |

### Data

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `dynamodb` | AWS DynamoDB client built from a region, and a repository to put, get and query items in one table | Serverless workloads, key-value at scale, AWS-native apps |
| `elasticsearch` | Elasticsearch client with helpers to index, search and delete documents | Full-text search, document indexing |
| `migrations` | PostgreSQL migrations with golang-migrate | Versioned database schema changes, reproducible deployments |
| `mongodb` | MongoDB connection and repository pattern using official Go driver | Document-oriented data, flexible schemas, rapid prototyping |
| `mysql` | MySQL connection pool with go-sql-driver/mysql and a startup ping | Relational data with SQL queries, transactional workloads |
| `postgres` | PostgreSQL connection pool with pgx v5 and a startup ping | Advanced relational data, JSONB, full-text search |
| `redis` | Redis client with go-redis and a startup ping | Caching, session storage, pub/sub, rate limiting backend |
| `repository` | Generic repository interfaces using Go generics | Data access abstraction, testable persistence layer |
| `s3` | AWS S3 client to upload, download and delete objects | Object storage, file uploads, static asset hosting |
| `sqlc` | Compile SQL to type-safe Go — write .sql files, get generated Go code | Type-safe Go generated from .sql files, no hand-written scanning |
| `sqlite` | SQLite database with modernc.org/sqlite (pure Go, no CGO) | Embedded databases, single-binary deployments, testing |
| `squirrel` | Fluent SQL query builder — type-safe query construction without string concatenation | Queries built at runtime from optional filters, without string concatenation |

### Resilience

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `bulkhead` | Concurrency limiter using semaphore pattern for load isolation | Keeping one slow dependency from taking all your goroutines |
| `circuit-breaker` | Circuit breaker for calls that can fail | External service calls that may fail or slow down |
| `idempotency` | Idempotency key middleware that replays the stored response on a retry | Operations that must be safe to retry (payments, webhooks) |
| `rate-limiting` | Token bucket rate limiting per client IP, as middleware for you to mount | Public APIs needing abuse prevention |
| `retry` | Retry with exponential backoff and jitter | Transient failures from external services or networks |
| `timeout` | Context-based timeout middleware for HTTP handlers | HTTP handlers that could hang |

### Patterns

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `cqrs` | Command bus and query bus with typed handlers | Separate read/write models for complex query patterns |
| `ddd` | Domain-Driven Design building blocks — AggregateRoot and DomainEvent | Business logic with rules worth modelling |
| `email-gateway` | Email gateway adapter with locale-aware templates | Transactional email sending |
| `event-bus` | In-process domain event bus with publish/subscribe pattern | Decoupled components communicating via domain events |
| `feature-flags` | Feature flag evaluation from an in-memory flag map | Features you want to switch on or off by name |
| `i18n` | Internationalization with message catalogs and locale middleware | Internationalization and localization |
| `outbox` | Transactional outbox: an event is stored first and published by a relay | Guaranteed event delivery with transactional consistency |
| `saga` | In-memory saga orchestrator with reverse-order compensation | Multi-service transactions that need rollback capability |
| `scheduler` | Interval-based periodic task scheduler | Tasks that run at a fixed interval |
| `worker` | Pool that runs long-lived jobs in goroutines until shutdown | Long-running work beside the requests |

### Security

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `audit-log` | Structured audit trail written through slog | Compliance, change tracking, security forensics |
| `auth-jwt` | JWT middleware that verifies tokens against a JWKS endpoint | JWT-based authentication for stateless APIs |
| `cors` | CORS middleware with an allow-list of origins | Browser-facing APIs needing cross-origin access |
| `encryption` | At-rest encryption helpers using AES-256-GCM | Storing secrets or personal data encrypted |
| `multi-tenancy` | Tenant resolver, context propagation, and HTTP middleware | SaaS applications serving multiple organizations |
| `oauth2` | OAuth2 authorization code flow and token introspection middleware | Logging users in at an OAuth2 provider, and checking the tokens it issued |

### Observability

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `health` | Liveness and readiness endpoints, /healthz and /readyz | Orchestrator readiness/liveness probes |
| `observability` | Prometheus metrics: request, latency and error collectors with a promhttp handler to mount | Dashboards and alerts on request rates, latency and errors |
| `request-id` | Request ID middleware with context propagation | Following one request through the logs |

### Frontend

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `htmx` | HTMX request and response header helpers for server-driven partials | Interactive pages rendered on the server |
| `static-assets` | Static file serving with embedded assets and cache headers | Serving CSS, JavaScript and images from the binary |
| `templ` | Type-safe Go HTML templating with templ — server-rendered components | Server-rendered HTML that the compiler checks |

### Quality

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `linting` | golangci-lint configuration with a curated set of linters | Static analysis and code style enforcement |
| `testing` | Test helpers and an example service test file | Tests that need pointers, JSON or a fixed time |
| `uuid` | Time-sortable UUIDs (UUIDv7) for database-friendly primary keys | Primary keys that sort by time and index well |
| `validation` | Request validation with go-playground/validator | Input validation for API request payloads |

### Infrastructure

| Capability | What it is | When to use it |
|-----------|------------|----------------|
| `ci-bitbucket` | Bitbucket Pipelines configuration with build and test steps | CI on Bitbucket |
| `ci-github` | GitHub issue templates and pull request template | Standardised GitHub issue and pull request templates |
| `ci-gitlab` | GitLab CI configuration with lint, test and build stages | CI on GitLab |
| `devcontainer` | VS Code Dev Container for consistent development environments | VS Code Dev Containers for reproducible environments |
| `docker` | Multi-stage Dockerfile and Docker Compose for local development | Containerized deployments, local dev with dependencies |
| `graceful` | Shutdown manager for services without the platform capability | Services without platform that must finish their work before they stop |
| `mailpit` | Local email testing with Mailpit (SMTP + Web UI) | Local email testing (dev-only SMTP) |
| `makefile` | Makefile with the common development targets | One set of commands for building, testing and running |
| `pre-commit` | An empty pre-commit configuration for you to fill with hooks | Checks that run on your machine before each commit |

<!-- end of the generated part -->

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
