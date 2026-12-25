# Changelog

All notable changes to verikt are documented here. Format follows [Keep a Changelog](https://keepachangelog.com/).

## [Unreleased]

### Upgrade notes

- **Re-run `verikt guide` after upgrading.** Category rule files are now scoped to the components in `verikt.yaml` that hold each capability's code, instead of hexagonal directories that layered, clean and TypeScript projects do not have. A category whose code sits only in a layer the project does not declare gets no file. The guide's output now depends on the verikt version as well as on `verikt.yaml` (ADR-008, amended), and the SessionStart hook regenerates it only when `verikt.yaml` changes.
- **New scaffolds with `health` pass the health handler to `NewRouter`.** `main` creates it so it can register readiness checks. Projects already scaffolded are unaffected.
- **Path patterns that can never match are refused.** `verikt check`, `verikt guide`, `verikt analyze` and every command that writes `verikt.yaml` stop on a pattern in `components[].in`, `check.exclude` or `severity_overrides` paths that contains `\`, is empty (including a bare `./`), has spaces around it, is absolute, has an empty, `.` or `..` segment, or has a malformed bracket class such as an unclosed `[` or `[z-a]`. A proxy rule with one in `scope` or `exclude` is reported invalid. `\` is a glob escape to both matchers, not a separator, so `internal\domain\**` matched nothing: an exclude excluded nothing and a component claimed nothing. The error shows the `/` form. If you used `\` to match a metacharacter literally (`\[`, `\*`, `\?`), write a bracket class instead: `[[]`, `[*]`, `[?]`. A class negated with `!` (`[!x]`) is refused too: the engine read it as "not x" and Go as "`!` or `x`". Write `[^x]`, which both read as "not x".
- **`rules.structure` directories are checked.** An empty, absolute or `..` entry in `required_dirs` or `forbidden_dirs` is refused by `check` and on save. An empty entry resolved to the project root, so a forbidden one always fired.
- **`verikt check` fails for a source file that nobody checked.** The engine now names every file it analysed, and `check` compares them with the source files of the project. A missing one is reported as `not_analysed` at error severity. A package in a folder named `target`, or `build` and `dist` in TypeScript, was skipped by its name and passed: it is checked now and may report violations you did not see before.
- **`verikt check` can fail where it passed.** It now sees code and imports that it missed before. Look first for `unchecked_import` and `not_analysed` in the report, and see [what check does not let pass unseen](https://verikt.dev/reference/cli/). It fails for:
  - An import through an alias of `tsconfig.json`, `jsconfig.json` or `package.json` that a dependency rule forbids, and an import in a `.vue`, `.svelte` or `.astro` file.
  - An import of a TypeScript file that no component holds, and in both languages an import of a test, build output or code behind a symlink. Give the file a component, or list it in `check.exclude`.
  - A component whose pattern matched only deeper in the project. A pattern starts at the project root: write `**/domain/**` for a folder at any depth.
  - A key in `verikt.yaml` that verikt does not know, an unknown name in `may_depend_on`, and two components with the same name.
  - A source file that is a symlink, a rule file with two YAML documents, two rules with the same ID, and the detectors `god-package`, `domain-imports-adapter` and `mvc-in-hexagonal` named in a rule file, where they never ran.
- **TypeScript projects scaffolded before this version keep their faults.** `verikt add` changes no file you may have edited, so scaffold a project with the same capabilities next to yours and take over by hand:
  - From `package.json`: `"type": "module"`, `tsx`, the scripts, and the versions. Merge it: a copy would drop your own packages. `drizzle-orm`, `mongoose` with its `mongodb`, `nodemailer`, OpenTelemetry and `vitest` had versions with known security problems.
  - In your source: a Fastify server with `platform` takes the logger as `loggerInstance`, the Hono `request-id` middleware awaits its handler, the Express `errorMiddleware` and `cors.ts` changed (below), and `node-cron` 4 stops a task asynchronously.
  - `eslint.config.js` in place of `.eslintrc.json`, and what `npm run lint` then finds.
  - `Dockerfile`, and `docker-compose.yml` without `NODE_ENV: development`: the image has no development packages, so the logger stopped the service.
- **A Go project with `request-id` keeps an empty `request_id` in its log.** In `middleware_requestid.go`, keep the ID under chi's `middleware.RequestIDKey`, as a new project does.
- **`verikt add` and `verikt decide` check `verikt.yaml` first.** A config the save at the end would refuse now stops them before `add` writes a capability file or `decide` asks a question.

### Added

- `verikt guide --no-hooks` writes the Claude rules and references without the hook scripts, the `.claude/settings.json` entries or `.verikt/.guide-hash`, for repositories that cannot let a hook run whichever `verikt` is on `PATH`. Set `guide.hooks: false` in `verikt.yaml` to make that the default for `verikt add` and every later `verikt guide`; `add` keeps the key when it rewrites the file. `verikt new` and `init` still write a new `verikt.yaml` and install the hooks, and `analyze --init` replaces `verikt.yaml` from defaults, dropping the key.

### Fixed

- **A rule file in `.verikt/rules` that is a symlink is reported as invalid, and the check fails.** It was read, wherever it led (INV-002, part of #42). The same holds for a symlinked `.verikt`, `.verikt/rules` or folder in it. Rule files in subfolders are read; they were ignored. Put the rule itself in the project.
- **A package in a folder named `target` is checked.** The Go import graph, the anti-pattern detectors and the function limits skipped every such folder, while `check` counted the component as covered. The text rules in `.verikt/rules` skip `target` only beside a `Cargo.toml` or `pom.xml`. TypeScript skips `build` and `dist` only beside a `package.json`.
- **More of a TypeScript project is checked.** Only `.ts` and `.tsx` files were read, so a forbidden import in a `.js`, `.jsx`, `.mjs`, `.cjs`, `.mts` or `.cts` file passed while its component counted as covered. `import()`, `import x = require()`, `import('...')` as a type and `require` with a plain template string were not seen in any file. A `.js` file beside the `.ts` file it was compiled from is left out. Imports through an alias are followed, and the scripts of `.vue`, `.svelte` and `.astro` files are read. Not checked: a name that is put together while the program runs, and an alias that only a bundler's config knows, which gives a warning when it starts with `@/` or `~/`.
- **One list decides which files are checked.** Go and the engine each walked the project and skipped folders by rules of their own, and what one of them left out passed. Go now names the files and the engine reads those.
- **`verikt check` reads a file the same way for every rule.** A zero byte hid the rest of a file from the text rules, the words in a PDF or an image could fail one, and a package named `vendor` or a comment on the `module` line of `go.mod` turned the dependency rules off. A file that a rule cannot read or parse is reported.
- **`verikt check` no longer fails for a package named `portfolio`** or any other that only contains the name of a layer, for a dependency that `may_depend_on` allows, or for `language: TypeScript`.
- **`--diff` and `--staged` keep what a deletion causes.** A deleted or renamed file was no change, so a component that lost its code passed. `--staged` reads the staged content, not the file on disk.
- **Generated TypeScript projects run the way their README says.** `mise run release-check` now installs, lints, tests, builds and starts them; nothing did before. It found:
  - `npm run lint` failed in every project (#81): ESLint 9 does not read `.eslintrc.json`. `linting` ships `eslint.config.js`, the Prettier config and the scripts `lint`, `lint:fix` and `format`, which hexagonal projects had without ESLint, and the generated code passes its own rules. The Makefile and the CI workflow lint when the project has that script.
  - `npm run dev` crashed on Node 24 and later in every project that imports a file of its own. Every project uses `tsx` now, and the `native_ts` feature is gone.
  - `package.json` lost `"type": "module"`, and `dependencies` was `null` when no capability needed a package (#84).
  - A Fastify service with `platform` and `bootstrap` stopped at startup: Fastify 5 takes a logger as `loggerInstance`.
  - `npm install` failed on Node 24 with `sqlite`; it uses `better-sqlite3` 12.
  - The Docker image of a Prisma project had no generated client and failed on its first query.
  - On Hono, `getRequestId()` returned nothing inside a handler.
  - `observability` traced only Node's own modules, not Express, ioredis or a database client. The scripts and the image now load `tracing.ts` with `node --import`, and it sends to the address in `OTEL_EXPORTER_OTLP_ENDPOINT` with the path that the standard adds.
  - A service with `platform` crashed in its image with the settings of `docker-compose.yml`, because `pino-pretty` was not installed.
  - npm 12 runs no install script that `package.json` does not allow. The project lists those of Prisma and `better-sqlite3`, and `npm run build` generates the Prisma client itself.
  - The Express error handler answered 500 to a body that is no JSON, and sent the message of an internal error to the caller. It keeps the status of the error, and a 5xx answer says only `Internal server error`.
  - With `NODE_ENV=development`, the Express `cors` middleware let every site call the API with the cookies of whoever visits it. Only `CORS_ORIGIN` counts now, so list your local frontend there.
- **Go capabilities do what their pages say.**
  - `retry`: `DoWithCheck` went on after an error that `IsRetryable` refuses. `Permanent(err)` ends the attempts from inside `Do`, a `Config` without a delay no longer panics, and one without `MaxAttempts` tries once.
  - `saga` stopped undoing at the first step it could not undo, and undid nothing when the context had ended.
  - `idempotency` replayed the body with status 200 and without its headers. **The stored form changed:** what a shared store holds from an older version is ignored, and that request runs again.
  - `api-versioning` read the `vehicles` of `/vehicles/7` as a version. `htmx` sets `Vary` on both answers and keeps what is there. `websocket` logs the ID that the server gave a request. `ci-gitlab` could not run its tests, because the race detector needs cgo.
- **What verikt says about a capability comes from its `capability.yaml`.** The same claims were typed into two Go tables, the guide's catalog, two matrix pages, the capabilities page and the cards of 65 website pages, and a wrong one had to be corrected in each. `capability.yaml` now holds `title`, `category`, `when_to_use` and `provides` beside `description`; `mise run capability-docs` writes those parts of the pages, with what a capability requires and suggests, and the tests fail while one of them says something else. The rest of a page is still written by hand. Every item under `provides` has to name code that a project has with the capability and does not have without it. It found:
  - Go `docs/PROJECT.md` promised a repository for MySQL and Redis, runtime metrics, and a CI pipeline for `ci-github`, which ships issue templates.
  - The website said that `pre-commit` runs golangci-lint, the tests and a commit message check in Go projects, whose hook list ships empty; that `ci-github` runs Actions there; that `health` serves `/health` and `/ready`; that HTMX ships as a static asset; and that TypeScript `worker` retries jobs.
  - The guide recommended Go `oauth2` for client credentials, `feature-flags` for gradual rollouts and Go `scheduler` for cron schedules. None of them ships.
- **Go `request-id` puts the ID in the request log.** The middleware kept it under a key of its own and the logger of `http-api` read chi's, so with the capability selected every line had `request_id=""`.
- **`verikt add` works in a TypeScript project.** It stopped with `missing required variable "PackageName"` in every one. It reads the framework and the ORM from `package.json` and adds the npm packages the capability needs. What you wrote there stays as it is, and a run that fails can be repeated. verikt says when the project has another major version or framework than the new files are for.
- **A text rule no longer skips a file without a word.** One that was not valid UTF-8 or could not be read was skipped, and the rules passed. Without an engine, files over 1 MB were skipped too. A binary file, such as an image, is left out.
- A dependency rule with a path pattern that does not compile fails the check. The pattern was dropped.
- `verikt check --path` works on a folder that is a symlink or whose name starts with a dot. It found no source there, so it reported every component as missing.
- **The testing-convention detector skips symlinked test files** (INV-002). `verikt analyze` and `verikt init` on a Go project counted a `_test.go` reached through a symlink, and its `t.Run` calls, as the project's own tests, so a link to code outside the project could change the reported test pattern.
- `verikt new` refuses a variable value a capability does not list in `choices`, naming the values it supports. TypeScript `rate-limiting` lists Express and Fastify only: on Hono it wrote Express middleware the server could not mount. On Hono, `verikt new` no longer offers it or warns about its absence in the terminal. Values are lowercase: `--set HttpFramework=Hono` is refused. The framework is not saved in `verikt.yaml`, so `verikt add` does not catch this, and the guide written into the project still suggests rate-limiting.
- Go `http-client` resends the request body on every retry, and sends a body it cannot rewind (one without `GetBody`) only once instead of retrying it empty.
- The Go circuit breaker admitted one more half-open probe than `HalfOpenMax`; the request that opens half-open now counts as the first probe.
- TypeScript `idempotency` ran an operation again when it had returned `null` or nothing, so void operations such as email sends were never deduplicated. Results are stored wrapped. The store no longer uses a parameter property, which Node's type stripping rejects, so `npm run dev` no longer crashes once it is imported. A custom `IdempotencyStore` must now return `{ result }` from `check`.
- Go `mysql` passes `MYSQL_CONN_MAX_LIFETIME` to the pool; it was read and dropped. A negative pool setting now stops the service at startup instead of meaning "no limit" or "never expire".
- Capability suggestions come from each `capability.yaml`, the one source `verikt new`, `init` and `guide` read. The hand-kept Go table, the manifests and the website had disagreed.
- `docker` ships the Go `Dockerfile` on every architecture; layered, clean and flat built from one that did not exist. It builds without a `go.sum`, its HEALTHCHECK probes a route the service serves on the port `HTTP_PORT` sets, and a `.dockerignore` keeps `.env` and `.git` out of the build context. `docker-compose.yml` gains MongoDB and no longer writes empty keys. The Go service can reach it: `bootstrap` connects with `MONGODB_URI` and `MONGODB_DATABASE` from `platform` config, and disconnects on shutdown.
- The app container in `docker-compose.yml` reaches each backing service by its compose name; it had no connection settings and dialled itself. Kafka advertises `kafka:19092` to the container and `localhost:9092` to the host. The TypeScript compose file runs a Kafka broker for `kafka-consumer`, gives each service a healthcheck and starts the app once they are healthy.
- `.env.example` uses the variable names the `platform` config reads; its `APP_`-prefixed keys were ignored.
- `.env.example`, the app's compose `environment:` and the Dockerfile `HEALTHCHECK`'s `HTTP_PORT` are written only for a service with `bootstrap`, the only `main` that reads them. Without it `.env.example` says the service reads no settings and the healthcheck probes port 8080. The hexagonal README no longer claims an `APP_` prefix, and without `bootstrap` says the service reads no configuration.
- A flat service with `bootstrap` builds `./cmd/<service>` in its Docker image; it built the stub `main` at the root, which starts no server. `make run` without `docker` runs the binary; the next target had been joined onto its line.
- `/readyz` runs its checks concurrently, each with a 2-second deadline, so one hung dependency no longer fails every check behind it. A failing check is logged at error level when it starts failing and at info level when it recovers, not on every probe.
- MySQL and Postgres compose healthchecks probe `127.0.0.1`, so the app waits for the server it will connect to and not the init server that listens only on the socket.
- The MongoDB disconnect error reaches shutdown instead of being dropped.
- Suggestions leave out a capability that conflicts with one already selected, in either direction: `worker` with `graceful` is no longer told to add `platform`.
- TypeScript `postgres` and `mysql` conflict. Both write `schema.prisma`, `drizzle.config.ts` and the database client and read one `DATABASE_URL`, so one silently replaced the other.
- `verikt add docker` names the files written before it that it leaves alone and that so lack the docker targets: the Makefile and `.gitlab-ci.yml`.
- The guide names the files a capability writes with its default variables: a TypeScript project on Prisma, the default, is no longer pointed at `drizzle.config.ts`. A manifest that does not parse, or capability files that cannot be listed, is reported once instead of silently leaving the directories out.
- `health` serves `/healthz` and `/readyz` without `bootstrap`. `/readyz` can report a dependency down: with `bootstrap`, the Postgres, MySQL, Redis and MongoDB connections are checked. A failed check is reported as `fail` and its error is logged, not returned.
- Compose images are pinned to major.minor, Kafka runs from `apache/kafka` (`bitnami/kafka` left Docker Hub), and the runtime image is a supported Alpine release. TypeScript compose ports are bound to `127.0.0.1`.
- Every Go architecture git-ignores `.env` and `.env.*`; only hexagonal did, and it missed `.env.production`.
- The TypeScript CI workflow pins actions to commit SHAs, and the Bitbucket pipeline uses the project's Go version.
- Go `observability` is described as Prometheus metrics; tracing comes with `platform`.
- `verikt guide` no longer describes the scaffolded layers of an architecture to a project that declares other components. verikt's own guide opened with "handler → service → repository → model" above a layer list of contracts, analysis and cli, and its "Adding Code" section sent agents to `internal/model/`. When `verikt.yaml` declares components that are not the scaffolded ones (layered: handler, service, repository, model; clean: entity, usecase, interface, infrastructure; hexagonal: domain, service), the summary, "Adding Code", the architecture-specific anti-patterns and the "Adding Code" section of the HTTP, data, patterns and frontend rule files give way to the project's own layer rules. An architecture name verikt does not scaffold no longer gets the hexagonal placement text either. The check matches component names, not directories. Projects scaffolded by verikt keep the prose, except TypeScript `hexagonal` projects, whose components (`domain`, `application`, `infrastructure`, `transport`) were never the `service`, `port` and `adapter` layers it described.
- Describe the Go DDD and core NATS capabilities as they are scaffolded in the wizard, guide, and website (#17).
- Describe the Go `elasticsearch` capability as it is scaffolded: a client that indexes, searches and deletes one document at a time. The wizard, guide and website no longer promise index management, index lifecycle management, search query builders or bulk operations, none of which the templates contain. `TestCapabilityDescriptionsOnlyClaimShippedFeatures` now checks the capabilities matrices, the whole concepts entry and the `matrix.go` description as well as the capability's own page, so a claim that outlives its code fails the build.
- Describe the Go `dynamodb` capability as it is scaffolded: a client built from a region and a repository with `PutItem`, `GetItem` and `Query` on one table. It no longer promises query builders, table operations or endpoint configuration. Its page said it requires `platform` while `capability.yaml` requires nothing.
- `elasticsearch` and `dynamodb` no longer suggest `docker`: the generated compose file has no Elasticsearch or DynamoDB service.
- `bootstrap` with `nats` or `elasticsearch` now compiles. The platform config reads `NATS_URL` and `ELASTICSEARCH_ADDRESSES` from the environment only, refuses empty or host-less values, and the NATS connection is drained on shutdown (#33).
- `bootstrap` with `scheduler`, `worker`, `bulkhead`, `kafka-consumer`, or more than one of `mysql`, `postgres` and `redis` now compiles. The scheduler and worker pool are registered with the lifecycle app and run until shutdown.
- A worker job that returns `ctx.Err()` on shutdown no longer makes the service exit with status 1.
- `curl -fsSL https://verikt.dev/install.sh | bash` returned 404. The installer lived in `scripts/`, which the docs deploy does not publish; it now lives at `website/public/install.sh`, and its test fails if a second copy appears.
- The SessionStart hook put `verikt guide`'s progress line on stdout ahead of its JSON, so Claude Code could not read it. Both generated hooks now run from `$CLAUDE_PROJECT_DIR` instead of whatever directory Claude Code started them in. Run `verikt guide` once to rewrite existing hooks.
- `verikt check --staged` failed any grep rule whose scope held none of the staged files, reporting it stale. Staleness is decided against the whole project; a narrowed run no longer overrides it. A rule with a staged file in its scope that the engine still matched nothing in is reported stale, as before, since passing it would hide a violation in that file.
- A component whose `in:` patterns overlap (`domain/**` and `domain/order/**`) reported each dependency violation once per matching pattern. It is reported once; two different imports in one file are still reported separately.
- `verikt new` overwrote an existing directory's files without warning. It now refuses a non-empty target unless `--force` is given (a directory holding only `.git` is fine), and rejects a name that is not a single directory name (`--name ..` scaffolded into the parent directory). The wizard applies both checks to its first answer, and `verikt new existing/` names `existing`, not `existing/existing`.
- `git init repo && verikt new repo` broke the repository: the scaffold's empty-directory cleanup deleted the empty directories git init leaves under `.git` (`objects/pack`, `refs/heads`). The cleanup no longer enters `.git`, and leaves alone any empty directory that existed before the scaffold.
- `verikt --version` was an unknown flag, though the install docs use it to verify an install. `verikt new --help` listed two of the four Go architectures.
- The release workflow's downgrade guard refused the stable release that follows its own prerelease (`sort -V` orders `v0.3.0` before `v0.3.0-beta.1`). Prereleases are now outside the comparison, `skip_upload: auto` keeps them out of the Homebrew formula, and `release.prerelease: auto` publishes them as GitHub prereleases, so `install.sh`, which follows the latest release, keeps installing the newest stable one. A tag that is not `vMAJOR.MINOR.PATCH` or `vMAJOR.MINOR.PATCH-PRERELEASE` is refused before anything is built.
- The symlink guard in the scaffold's empty-directory cleanup could never fire (INV-002); only WalkDir not following links kept it safe. It now checks every symlink before anything else.
- A proxy rule scoped with a leading `./` (`./**/*.go`) matched nothing in the engine, while Go called the rule valid, so `verikt check` reported it stale instead of checking it. The engine now drops a leading `./` as Go does, and the shared glob fixture covers it. A component written `in: ["./internal/domain/**"]` was also reported as `orphan_package` for every package in it; that check now drops the `./` too.
- `verikt new services/api --output-dir ws` dropped `services/` and scaffolded into `ws/api`. It now scaffolds into `ws/services/api`. A path argument that leaves `--output-dir` (absolute, or climbing with `..`) is refused instead of overriding it.
- `rules.structure.required_dirs` and `forbidden_dirs` entries written with `\` (`internal\utils`) looked for a directory with a backslash in its name, so a forbidden directory was never found. They accept `\` as a separator and are trimmed, as `check.allowed_entrypoints` already was.
- A proxy rule whose `scope` could not match was reported "stale: scope matches 0 files". It is reported invalid, naming the pattern.

### Changed

- **Flat and layered layout.** The datastores move from `repository/` to `repository/mysql`, `repository/postgres` and `repository/redis`, and the Kafka consumer from `handler/` to `handler/kafka`. They had shared one package and overwritten each other's `connection.go` and `handler.go`. A project scaffolded before this change keeps its layout, but `verikt add` now writes to the new paths, so `verikt add bootstrap` on such a project imports packages that don't exist. To migrate, move each `connection.go` into `repository/<backend>/` and change its package clause to `package <backend>` (`mysql`, `postgres` or `redis`), move the Kafka consumer's `consumer.go` and `handler.go` into `handler/kafka/` with `package kafka`, then update the imports. Layered projects use the same paths under `internal/`.
- **Shutdown order.** `lifecycle.App` now waits for its components to stop before running the shutdown hooks, within the shutdown timeout, so a connection is no longer closed under a job that is still running. The hooks always get at least 5 seconds, even when the components used up the timeout. If a component is still running at the deadline, `Run` returns an error that includes the failure of any component that failed. In `bootstrap`, otel shuts down last, and a new `main_drain` partial runs before the connections close. NATS uses it, so in-flight handlers can still reach the datastores.

## [0.3.0] — 2026-11-27

Issues #8 to #18, then #24, #28, #29, #30 and #32, then the findings of a
three-lens review of this release (red team, security, agent safety; #36). Most are cases where verikt
reported success for something it had not done: an installer that skipped verification when it could not verify, a
hook that never reported a violation, scaffolds that failed their own
`verikt check`. Read *Upgrade notes* before upgrading; several change what an
existing pipeline sees.

### Upgrade notes

- **An unavailable engine stops `verikt check`.** If the embedded analysis engine
  cannot be extracted — an unwritable cache directory, for example — the check now
  fails with `analysis engine unavailable`, followed by the underlying cause, instead
  of a generic message. Pass `--allow-degraded` to skip the built-in detectors (with a
  warning on stderr) and check only proxy rules and decision gates. It is refused with
  `--detectors`, which would leave nothing to check.
- **`--diff` and `--staged` now include renamed files.** They used git's `ACM` filter,
  so every finding in a file the branch had renamed — including renamed and then
  edited — was filtered away. Findings that were hidden this way will now appear, and a
  pipeline gating on `--diff main` can newly fail without any change to your code.
- **Two new structure detectors, both at warning severity**, so neither changes the
  exit code unless you raise it. `live_dot_claude_fixture` is always on: it reports a
  `.claude/` directory holding `rules/` or `skills/` under a `test`, `tests`,
  `testdata`, `fixtures`, `evals`, `examples`, `__tests__` or `__fixtures__` path, and
  a standalone `CLAUDE.md` or `CLAUDE.local.md` inside a fixture case
  (`testdata/<case>/CLAUDE.md`). Claude Code loads these on demand once it reads or
  edits a file in that directory, so an agent working on the fixture takes them as
  live instructions. `cmd_allowlist` (Go) is off until you set
  `check.allowed_entrypoints`; it then reports any `package main` under `cmd/` or at
  the module root that the list does not name. Waive a specific finding with a
  `severity_overrides` entry under the detector's name (`severity: ignore`, a
  `reason`, and `paths`), or make one blocking with `severity: must`.
- **Two new checks read CI, script and container files, both at warning
  severity** and on for every project and language. `silent_ci_swallow` reports
  `continue-on-error: true` in GitHub workflows, `|| true` or `|| :` followed by a
  read of `$?`, and `|| true` / `|| :` / `|| exit 0` after a test, lint, check or
  migration command. `mutable_install_url` reports `curl | sh`,
  `/releases/latest/download/`, `raw.githubusercontent.com` URLs on a branch,
  workflow `uses:` pinned to a branch, and Dockerfile `FROM` images that are untagged
  or `:latest`. They read `.github/workflows/`, lefthook files, `scripts/**/*.sh`,
  `.claude/hooks/**/*.sh`, Makefiles and Dockerfiles. Neither changes the exit code
  unless you raise it. A `PostToolUse` hook written by an older `verikt guide` is
  reported (it ran `verikt check ... || true`); re-run `verikt guide` to replace it.
  To accept one line, add `# verikt:allow <rule> reason="..."` on it or in the
  comment lines directly above it; a malformed marker allows nothing and is itself
  reported as `invalid_allow_directive`. To waive or raise a rule for a path, use
  `severity_overrides` under the rule id with `severity: ignore` or `severity: must`.
- **Cursor's rules moved to `.cursor/rules/verikt.mdc`.** Cursor deprecated
  `.cursorrules`. The next `verikt guide` moves verikt's section out of `.cursorrules`,
  keeps your own content there, and deletes the file only if verikt's section was all
  it held. Commit the new file.
- **Commit `AGENTS.md` and `.verikt/references/`.** `verikt guide` can now write a
  section of `AGENTS.md` (`--target agents`), and every target's always-loaded file
  now points to on-demand references under `.verikt/references/`. Without that
  directory in the repository, the agent is sent to files that don't exist.
- **Projects scaffolded with an earlier version keep their old components.**
  `verikt new` used to write hexagonal components into `verikt.yaml` for every
  non-flat architecture, so clean and layered projects failed their own check, and
  `platform/` packages were orphans in every architecture. Regenerating is not needed;
  copy `components`, `rules.structure.required_dirs` and `check` from a fresh
  `verikt new --arch <your arch>` into your `verikt.yaml`. The new `app` component
  classifies `cmd/` and `internal/bootstrap/`, so `check.exclude: [cmd/**]` is no
  longer needed and can go.
- **Generated HTTP code changed shape.** Projects scaffolded earlier keep working;
  these notes matter when you copy code from a new scaffold into an old one or run
  `verikt add` against one. `NewRouter(logger)` is now
  `NewRouter(logger, timeouts, registerAPI)`: JSON routes are registered through
  `registerAPI` inside a group that carries the request timeout, and streaming routes
  sit outside it. `NewHTTPServer(addr, handler, logger)` is now
  `NewHTTPServer(addr, handler, timeouts, logger)` and sets explicit read, header,
  write and idle timeouts, taken from `http.read_timeout` and `http.write_timeout` in
  `config.yaml`. The sse capability's `SSEHandler` function is replaced by
  `NewSSEHandler(keepAlive)`, mounted at `/events`; websocket's hub is mounted at
  `/ws`. (#24, #29)
- **WebSocket upgrades are same-origin.** The websocket template accepted every
  `Origin`, which let any site open a connection with a signed-in user's cookies. It
  now uses gorilla/websocket's same-origin check. A browser client on another origin
  is refused until you set `CheckOrigin` to an allow-list. (#29)
- **`bff` requires `bootstrap`.** The gateway is constructed and mounted in
  `internal/bootstrap`, the only composition root that wires capabilities; without it
  the generated gateway was never served. `verikt new` and `verikt add bff` add
  `bootstrap` (and `platform`) for you. `verikt add` never overwrites files, so in an
  existing project `cmd/<name>/main.go` is left alone: make it call
  `bootstrap.Run(version)` as a fresh scaffold's does. Backends now come from
  `BFF_SERVICES` and endpoints from `Routes()`, which is empty, so the gateway serves
  nothing until you declare a route. (#32)
- **`go.mod` targets the Go version verikt detects.** New projects used to get
  `go 1.22` regardless of the toolchain. They now get `--set GoVersion` when given,
  else the installed toolchain's major.minor, else `1.22`. A project scaffolded on Go
  1.26 says `go 1.26`, which older toolchains refuse to build; pass
  `--set GoVersion=<older>` to target them. `verikt add` uses the version in the
  project's `go.mod`. (#30)
- **No Windows archives.** The Windows build shipped without the engine, so
  `verikt check` could only fail there. Releases are macOS and Linux, amd64 and arm64.
- **Installing no longer runs `verikt setup`.** Neither the Homebrew formula nor the
  install script registers verikt with your agents any more. Run `verikt setup`
  yourself, or pass `--setup` to the install script.

- **`verikt check` validates `severity_overrides` and `check.allowed_entrypoints`
  before it runs.** An override severity must be `must`, `should` or `ignore`, and
  `ignore` needs a `reason`. `severity: info` used to turn an error into a finding
  that passed even under `--strict` and never appeared under WAIVED; a
  `verikt.yaml` that uses it, or another unknown value, now stops the check with a
  message naming the entry.
- **The engine's grep rules match the documented meaning of `must-contain`,
  `must-not-contain` and `file-must-contain`.** The Rust engine reported the
  compliant line or file and missed the violating one; the Go fallback was right.
  A proxy rule that relied on the engine's behaviour, typically `must-not-contain`
  used to exclude lines, now reports the lines it used to skip: rewrite it with
  `must-contain`. A proxy rule with no `severity` is an error, as documented; the
  engine ran it as `info`.
- **`--diff` sees untracked files and works in monorepos.** `--diff` now includes
  files git does not track yet, compares paths relative to the checked project, and
  reads file names with non-ASCII characters verbatim. Findings these filters used
  to drop will appear, so a `--diff` gate can newly fail without a code change.
- **Waivers stay visible.** A `# verikt:allow` marker now lists the finding under
  WAIVED with its reason instead of hiding it, and waivers are kept under `--diff`
  and `--staged`.
- **The engine cache must be private.** verikt stops with an error instead of
  running the engine when its cache directory (`<user cache dir>/verikt`) or the
  `engine-<hash>` directory inside it is a symlink, is not a directory, is group- or
  world-writable, or is owned by another user. verikt has always created them as
  `0700`, so only a hand-made or shared cache is affected. `sudo verikt` with a
  cache owned by your user is refused for the same reason.
- **`verikt guide` refuses symlinks.** It stops, naming the path, when a file it
  writes or reads (`AGENTS.md`, `.cursor/rules/verikt.mdc`, `.claude/rules/*`,
  `.claude/settings.json`, the hook scripts, `.verikt/references/*`) or a directory
  above it inside the project is a symlink. A symlinked `AGENTS.md` was copied into
  the repository, and a symlinked hook script overwrote the file it pointed to.
- **`verikt guide --catalog-only` refuses in a project with `verikt.yaml`.** It
  used to delete `.verikt/references/architecture.md` and strip the layer rules
  from every target.
- **Claude Code rule files use `paths:` frontmatter.** Claude Code ignores `globs:`,
  so every `verikt-<category>.md` loaded in every session. The index now has no
  frontmatter and loads at launch; category files load when Claude works on a
  matching path. `verikt guide` removes generated `verikt*.md` files the current
  run did not write; files without verikt's generated header are never touched.
- **Generated security defaults changed (new projects and `verikt add` only).**
  Existing generated code is yours and is not rewritten. In new code:
  `middleware.RealIP` is gone from the router (it trusted client-supplied
  `X-Forwarded-For`); `decodeJSON(w, r, dst)` caps bodies at 1 MiB;
  `RateLimiter(ctx, rps, burst, logger)` stops with `ctx` and tracks at most
  100,000 clients; `Idempotency(store, scope, logger)` scopes replays to the caller,
  method and path; `Tenant(resolver)` resolves the tenant from verified auth and
  starts with `tenant.NotConfigured`, which refuses every request until you replace
  it; oauth2's `HandleOAuth2Callback` is replaced by `OAuth2Flow` (`Login`,
  `Callback`); CORS panics at startup on `*` with credentials; `docker-compose.yml`
  publishes ports on `127.0.0.1` only. The other generated changes are listed under
  *Security*. The new rate limiter reads chi's `middleware.GetClientIP`, added in
  chi v5.5.0: `verikt add rate-limiting` in a project that pins an older chi needs
  `go get github.com/go-chi/chi/v5@latest` before it compiles.

### Added

- **`AGENTS.md` target** (`verikt guide --target agents`), for Codex, Antigravity and
  other agents that read it. verikt writes only the section between its markers. (#13)
- **Two-tier guide output.** Always-loaded files hold compact writer rules; layer
  detail, the capability catalog, the review checklist and (with `--catalog-only`) the
  scaffold interview move to `.verikt/references/`. `TestGuideOutput_InstructionCount`
  (at most 30) and `TestGuideOutput_TokenBudget` (at most 1,500) enforce INV-001 on every
  target, replacing the 3,100-token exception the combined file needed. (#13)
- **`verikt setup --codex` and `--antigravity`.** Opt-in: verikt writes a marked
  section of `~/.codex/AGENTS.md` or `~/.gemini/GEMINI.md` and leaves the rest of the
  file alone. These locations have not yet been checked against the vendors'
  documentation (#19). (#13)
- **`verikt check --allow-degraded`.** (#9)
- **`verikt check --strict` and `check.fail_on: warning`** make warning-severity
  findings fail the check, for every category: built-in detectors, anti-patterns,
  proxy rules and decision gates. `--strict` takes precedence over `fail_on`; any
  `fail_on` other than `error` or `warning` stops the check with an error. Without
  either, warnings still pass. The last line of terminal output now gives the counts,
  the verdict and the reason (`0 errors, 3 warnings — passed (use --strict to fail on
  warnings)`), and `-o json` adds `fail_on`, `error_count`, `warning_count` and
  `info_count` beside `result`. (#21)
- **`silent_ci_swallow` and `mutable_install_url` checks**, at warning severity, with
  a shared inline marker, `verikt:allow <rule_id> reason="..."` in `#`, `//` or
  `<!-- -->` comments. `check.silent_ci_swallow.extra_commands` adds your own
  verification commands; `check.mutable_install_url.include_docs: true` also scans
  fenced code in `README.md` and `docs/**/*.md`. The template security test runs both
  checks over every shipped Dockerfile, CI config and Makefile template; it found the
  GitLab CI and devcontainer templates piping golangci-lint's `install.sh` from
  `master` into `sh`, and both now `go install` a pinned v1.64.8, matching the v1
  `.golangci.yaml` the linting capability writes. (#15)
- **`optional: true` on a component** skips the missing-component check for it. The
  guide labels optional components. (#18)
- **`platform` and `app` components** in every scaffolded Go architecture except flat:
  `platform` for capability-written cross-cutting code (optional; depends only on the
  innermost layer), `app` for the composition root. (#18)
- **`cmd_allowlist` and `live_dot_claude_fixture` structure detectors**, at warning
  severity. (#15)
- **Build-provenance attestation step** in the GitHub Actions release workflow, for
  every archive in `checksums.txt`. It only runs when that workflow builds the release;
  GitHub Actions does not currently run for this repository, so a release built
  locally carries no attestation. Verify one with
  `gh attestation verify <archive> --repo diktahq/verikt`. (#11)
- **Local enforcement for contributors.** GitHub Actions does not run for this
  repository, so nothing checks a change after it is pushed. `lefthook` runs gofmt,
  golangci-lint and short tests on staged packages at pre-commit, and `mise run verify`
  (build, vet, format, `go mod tidy -diff`, tests, lint, shellcheck, installer tests) at
  pre-push. `mise run release-check` is the full suite before a release: engine gates, a
  freshly built engine, the race detector, compiled scaffolds and the debt baseline.
  golangci-lint is 2.15.0, with gosec, errorlint, nilerr and exhaustive enabled. See
  `CONTRIBUTING.md`. (#12)

### Fixed

- **The PostToolUse hook checks files the agent just created.** It runs
  `verikt check --diff HEAD`, and `git diff` never lists untracked files, so every
  finding in a new file was filtered away and the hook stayed silent. `--diff` now
  includes untracked, non-ignored files. Paths are relative to the checked project,
  so `--diff` and `--staged` work in a subdirectory of the repository, where every
  finding used to be dropped; names git would quote are read verbatim; a symlink
  replaced by a regular file counts as changed; and `--staged -o json` with nothing
  staged prints JSON. (#36)
- **The hooks say what went wrong.** The PostToolUse hook names proxy rules that
  could not run (stale or invalid) instead of reporting an unreadable report, and
  the SessionStart hook tells the agent when regenerating the guide fails instead of
  exiting silently. (#36)
- **A proxy rule with no `severity` fails the check on the default engine.** The
  documented default of `error` was applied to a copy and never reached the engine,
  which read the empty severity as `info`. An unknown severity maps to error in both
  directions. (#36)
- **The engine's grep rules are no longer inverted.** `must-contain`,
  `must-not-contain` and `file-must-contain` reported compliant lines and missed
  violations on the Rust engine. It now matches the Go implementation, and the
  parity test covers all three fields and the match text, which is cut at 120 bytes
  on a character boundary in both. A `file-must-contain` rule with no `pattern` no
  longer flags every line. The generated `cap-tracing-context` rule is written with
  `must-contain`. (#36)
- **Waived findings are reported.** `verikt:allow` markers record the finding under
  WAIVED (`waived[]`) with the marker's reason, waived proxy-rule findings are
  reported under `--proxy-rules`, `--rule` and `--allow-degraded`, and `--diff` /
  `--staged` keep the waivers in the changed files. (#36)
- **`cmd_allowlist` is not hidden by `//go:build !ignore`.** Any constraint that
  mentioned `ignore` excluded the file; now only one that cannot be true without
  `ignore` does. (#36)
- **`verikt guide` and `verikt setup` write only regular files inside the
  project.** See *Upgrade notes*. Writes are atomic. (#36)
- **`verikt guide` refuses content that contains its own section markers**, for
  example from a component name, so a later run is never locked out of the file. (#36)
- **`invalid_allow_directive` quotes at most 80 bytes** of the offending comment. (#36)
- **The guide's HTTP middleware table matches the router**: Recoverer first, and no
  RealIP. (#36)
- **Inline waivers and override waivers are reported together.** When a
  `severity_overrides` waiver matched, the run reported only those and dropped
  every `verikt:allow` waiver from WAIVED and `waived[]`. (#36)
- **A grep rule with a regex the engine cannot compile is invalid**, whichever
  field holds it. A bad `must-contain`, `must-not-contain` or `file-must-contain`
  was dropped, so the rule ran without that check and reported Valid. (#36)
- **`--staged -o json` with nothing staged reports the configured `fail_on`**, not
  always `error`. (#36)
- **Generated `idempotency` and `oauth2` stores stay fast when full.** The
  idempotency store sweeps expired entries at most once a minute instead of scanning
  every entry on every write once full. The oauth2 state store keeps pending logins
  oldest-first and never scans them all; when it is full a new login evicts the
  oldest pending one, so a flood of `/auth/login` requests can make one user retry
  instead of locking every user out for 10 minutes. (#36)
- **Website docs match 0.3.0 output.** Guide excerpts are real `verikt guide`
  output instead of invented examples; experiment citations say they were measured
  on the pre-0.3.0 single-file guide with one model (claude-sonnet-4-6); claims of
  "0 extra tokens" and of committed artifacts for every experiment are corrected;
  the `--catalog-only`, hook, `--diff`, waiver and override-validation pages match
  this release. (#36)
- **The experiment harness reads `.cursor/rules/verikt.mdc`**, which the cursor
  target writes; it read `.cursorrules`. (#36)
- **Feature flags are wired for Go, and `requires_features` is enforced.** Go
  templates got no `.Features`, so nothing could be gated on the Go version, and
  `requires_features` was parsed but never enforced (ADR-007). The Go provider now resolves `.Features` from the target version
  (`--set GoVersion`, the installed toolchain, or the architecture default), and
  `verikt new` and `verikt add` stop before writing anything when a capability or
  architecture needs a feature the target lacks, naming the capability, the feature,
  the version that provides it, and how to target it. Version detection runs outside
  the current directory, so a `go.mod` there cannot trigger a toolchain download;
  development builds fall back to the default. (#30)
- **Handler-package capabilities compile in every architecture.** `api-versioning`,
  `htmx`, `i18n`, `idempotency`, `oauth2`, `request-id` and `static-assets` declared
  `package httphandler`, so clean, layered and flat projects with any of them failed
  to build (`sse` and `websocket` had the same fault, fixed with #29). `api-versioning` also used an undefined type, and
  `static-assets` embedded a `static/` directory it wrote somewhere else; its assets
  now live in `static/` next to the HTTP handler. `bff`, `elasticsearch` and `nats`
  now take their package name from the directory the architecture maps them to, as
  every other capability does. A static test checks every capability's package
  clauses against every architecture. (#28)
- **One router per project.** With `http-api`, clean and layered projects built a
  `ServeMux` router of their own and called a `NewRouter` that clashed with the
  capability's, so they did not compile. `main.go` now serves the capability's chi
  router; without `http-api` the architecture's router is served through an
  `http.Server` with explicit timeouts instead of a bare `ListenAndServe`. A project
  with only `platform` compiles. (#24)
- **Streams outlive the request timeout.** SSE and WebSocket routes were mounted
  under the same timeout as JSON routes, so every stream was cut off after it. They
  now register outside the timeout group; SSE moves its write deadline forward on
  every write and the WebSocket hub sets its own read and write deadlines, while JSON
  routes keep theirs. With the `timeout` capability, its middleware is the one applied
  to the API group. (#29)
- **The BFF gateway is race-free, bounded and wired.** `FanOut` appended results
  without its mutex when a call named an unknown service, losing a result and racing
  with in-flight calls; unknown services now fail with `ErrUnknownService`. Upstream
  bodies are capped at 1 MiB (`WithMaxResponseBytes`), backend error statuses come
  back as `*StatusError`, and with `observability` backend calls propagate the trace.
  The handler maps upstream failures in one place and never returns upstream error
  text. (#32)
- **Capability order no longer breaks the build.** Partials rendered in the order
  capabilities were typed, so `--cap health,http-api,bootstrap` and
  `--cap bff,http-api` used `router` before http-api declared it. Capabilities are now
  sorted so each follows the ones it requires, keeping your order otherwise; a
  `requires` cycle is reported by name.
- **Generated Go is gofmt-clean as written.** `internal/bootstrap/bootstrap.go` listed
  capability imports out of order, and structs with conditional fields (`config.go`)
  were misaligned. Rendered `.go` files now go through `go/format`, so the output is
  clean even when the post-scaffold hooks are skipped or `go mod tidy` fails before
  `gofmt` runs.
- **`ddd` and `event-bus` together compile.** Both wrote `domain/event.go`, so the one
  rendered last replaced the other and `--cap ddd,event-bus` failed with
  `undefined: DomainEvent`. event-bus's file is now `domain/eventbus.go`. `graphql`
  and `templ` collided the same way on `tools.go`; they now write `tools_gqlgen.go`
  and `tools_templ.go`. A test rejects two capabilities writing the same file.

- `verikt add` places capability files where the project's architecture puts them,
  using the same path mappings, `ArchPaths` and partials as `verikt new`. Before, clean,
  layered and flat projects got hexagonal paths (`adapter/`, `service/`, `domain/`) and
  failed their own `verikt check`. `add --dry-run` reports the same paths, `add` no
  longer leaves empty directories behind, and a `verikt.yaml` with a missing or unknown
  `architecture:` is rejected before anything is written. (#23)
- **The install script downloads an archive that exists.** It requested
  `verikt_<os>_<arch>.tar.gz`; releases publish `verikt_<version>_<os>_<arch>.tar.gz`.
  `latest` is now resolved to a concrete tag first. (#8)
- **The install script fails closed.** A missing checksum entry, a mismatched hash, or
  no `sha256sum`/`shasum` on the machine each stop the install. The old script
  installed with a warning when the entry was missing, and when no hash tool existed
  it set the computed hash to the expected one, so the comparison always passed. Every download uses `curl -f`, and `VERIKT_VERSION`
  must be a semver tag. (#8)
- **The engine error names its cause.** The reason extraction failed was discarded, so
  the user saw only that the engine was required. (#9)
- **`--diff` rejects an empty ref or one starting with `-`**, which git would have read
  as an option. (#9)
- **The Claude Code `PostToolUse` hook reports violations.** `verikt-check.sh` ran the
  check with `|| true`, which forced the exit code to 0, so it never reported a
  violation. It now counts violations, anti-patterns, proxy-rule violations and
  decision violations, and reports an unreadable failure as unverified rather than as
  a pass. (#10)
- **The guide-refresh hook works on macOS**, using `sha256sum` or `shasum -a 256`,
  whichever exists. (#10)
- **`.claude/settings.json` is merged safely.** verikt refuses to write a file that
  is not valid JSON or whose `hooks` has the wrong type, updates its own entries in
  place, keeps yours, and writes atomically, preserving the file mode. (#10)
- **A cached engine is verified before it runs.** It is used only if it is a regular
  file (not a symlink) of the right size, executable, and matching the embedded
  SHA-256; anything else is extracted again. Cache directories are created `0700`,
  and the cache root and engine directory are refused if they are symlinks, are
  not directories, are writable by others, or belong to another user, checked
  before a cached copy is used. (#11, #36)
- **The capability matrix covers all 65 Go capabilities and 4 architectures.**
  `matrix.go`, which feeds the generated `docs/PROJECT.md`, covered 21, so the rest
  were silently left out. Parity tests tie the matrix, the reference doc and the
  website to the templates. Published counts went from 63 to 65. (#14)
- **`dynamodb`, `feature-flags`, `multi-tenancy` and `s3` scaffold again.** Each
  required a `config` capability that does not exist, so `verikt new` failed for all
  four. `mongodb` and `sqlite` suggested it too; they now suggest `platform`. The
  TypeScript `http-api` suggested a nonexistent `validation`. A test now rejects any
  dangling `requires`, `suggests` or `conflicts` entry. (#16)
- **Scaffolded projects pass their own `verikt check`.** `verikt.yaml` takes its
  components from the chosen architecture's manifest. Empty clean and layered layers
  get a `doc.go` instead of `.gitkeep`, so the empty-layer warning stays quiet on a
  fresh scaffold. Adapters with fixed package names get their own subdirectory in
  clean, layered and flat, instead of putting two packages in one folder. Flat
  projects with `testing` or `saga` no longer fail with `mkdirat: empty path`. Covered
  by `TestScaffoldPassesCheck` across four architectures. (#18)
- **Shared guide files with malformed markers fail closed.** Copilot and Windsurf
  files whose verikt markers were broken got a second section appended; verikt now
  refuses to write them and says why. (#13)
- **A feature-matrix or version-detection error no longer scaffolds with every
  feature flag silently off.** (#12)
- **Engine request frames are bounded at 64 MiB**, and `rules.functions` limits
  outside the `int32` range are rejected. (#12)

### Security

- **`install.sh` downloads over HTTPS only.** Every request is pinned to
  `--proto '=https' --tlsv1.2`, redirects included, and any other scheme is refused.
  The binary is installed with `install -m 0755`, owned by root when sudo is needed,
  and a `TMPDIR` containing a quote no longer breaks the cleanup trap. (#36)
- **The release workflow is read-only by default.** Only the publishing job gets
  `contents: write`, the engine-build checkout drops its credential, and `cross` is
  pinned to 0.2.5. GitHub Actions does not currently run for this repository. (#36)
- **Generated code (new projects and `verikt add`):**
  - multi-tenancy: the tenant is resolved through a `TenantResolver` from verified
    auth; the `X-Tenant-ID` header is never trusted.
  - http-api: no `middleware.RealIP`; request bodies are capped at 1 MiB.
  - rate-limiting: bounded client map, and the cleanup goroutine stops with its
    context.
  - idempotency: replays are scoped to caller, method, path and key; stored
    responses are capped at 1 MiB, and expired entries are evicted.
  - oauth2: `state` is single use and bound to the browser by an HttpOnly, Secure,
    SameSite=Lax cookie compared in constant time; the token response is
    `Cache-Control: no-store`.
  - cors: only the exact matched origin is echoed, with `Vary: Origin`.
  - websocket: messages over 64 KiB close the connection; connections are keyed by
    a server-generated ID, not the client's `X-Request-ID`; `Broadcast` does not
    hold the hub lock while writing.
  - sse: event names with CR or LF are rejected, and multi-line data is sent one
    `data:` line per line.
  - bff: backend redirects are not followed, and a path must start with exactly
    one `/`.
  - mailpit: CR or LF in from, to or subject is rejected before connecting.
  - docker-compose: ports are published on `127.0.0.1`; `.gitlab-ci.yml` pins
    `docker:27-dind`. (#36)

### Changed

- **`silent_ci_swallow` and `mutable_install_url` read more shapes.** Escaped
  quotes outside quotes, YAML quoted `run:` values, `{ …; } || true`,
  `|| /bin/true`, `|| (exit 0)`, a Makefile `-` prefix on a verification command,
  `sh -c "…"`, shell options before a script, `env -u`, `cargo +toolchain` and
  `continue-on-error: ${{ true }}`; downloads piped into a shell through
  intermediate stages, `/bin/sh -c "$(curl …)"`, `sh -ec`, backticks and
  `source <(curl …)`. Both still ship at warning. Old and new produced identical
  findings over about 100 local repositories and 1,205 Go modules. `cmd || echo`
  and a verification used only as an `if` condition are not covered. (#36)
- **`silent_ci_swallow` reads redirections and tight groups.** A command whose
  output is redirected (`go test ./... 2>&1 || true`, `&>log`) is no longer cut at
  the `&`; `{ go test ./...;} || true`, `(pytest) || true`, `sh -c "…" _` and
  `bash -euo pipefail script.sh || true` are read; a next-line
  `continue-on-error: ${{ true }}` or `'true'` counts. A subshell that ends with
  another command, such as `(go test ./...; echo done) || true`, is no longer
  reported, because its status is the last command's. `mutable_install_url` reads
  `| bash -o pipefail` and `| bash +e` at the end of a download pipeline. Over 85
  local repositories and 261 Go modules this added 10 findings, all from the
  redirection change, and removed none. (#36)
- **`context_background_in_handler` checks for a request, not a package name.** It
  took any package path containing `handler`, `controller`, `adapter`, `transport` or
  `api` as a handler, so it reported `context.Background()` in `main()` under
  `api/cmd`, in a CLI command under an `...adapter` package, and in any package
  named like `rapid` or `capital`, while a real handler in a package named `web` was
  never checked. It now reports `context.Background()` only when it is passed to a
  call while a named `*http.Request` or `context.Context` parameter is in scope, in
  any package, and stays silent for deferred and error-path cleanup, goroutines,
  `context.With*` derivations, setup calls and logging. The message names the
  parameter to use (`use r.Context()`, `pass ctx`). Found by the ADR-012 corpus run;
  each wrong shape is now a `detector-restraint` case. (#36)
- **`live_dot_claude_fixture` reports only what Claude Code loads from a nested
  directory.** A fixture `.claude/` is reported when it holds `rules/` or `skills/`,
  the two entries Claude Code documents loading on demand below the working
  directory. `agents/`, `commands/`, `hooks/`, `settings.json`, `settings.local.json`
  and a nested `.claude/CLAUDE.md` are not reported: subagents are found by walking
  up, settings and hooks are read from the root, and the rest are not documented to
  load from a subdirectory. A standalone `CLAUDE.md` or `CLAUDE.local.md` inside a
  fixture case is reported. Matching ignores case; `__tests__` and `__fixtures__`
  count as fixture paths; the remedy is worded for any language. The ADR-012 corpus
  run found the earlier markers wrong: of 1,025 findings over 26 local
  repositories, 628 were `.claude/` directories holding only `agents/` or
  `commands/`. (#36)
- **The template security test enforces more of INV-003.** It rejects RealIP, a
  tenant read from a header, a joined CORS allow-list, an idempotency key hashed
  alone, and Docker images without a version tag, and asserts that required
  controls (body limits, `Vary: Origin`, read limits) stay in place. (#36)
- **`mise run release-check` compiles generated projects.** It runs
  `TestScaffoldBuilds`, which scaffolds every architecture with several capability
  sets (including the orderings, the `ddd`/`event-bus` pair and the renamed adapter
  packages above) and runs `go build` and `go vet` on each. `verikt check` compiles
  nothing, and GitHub Actions does not run, so this local gate is the only compile
  check of generated code. It downloads modules, so it needs network access. (#24)
- **The template security test rejects a WebSocket `CheckOrigin` that returns
  `true`** unconditionally, with fixtures proving the pattern fires. (#29)

- **One pass/fail rule for every finding.** Proxy rules and decision gates failed
  only on the literal severity `error`, while built-in detectors had their own
  loop. All four now go through the same decision: `error` fails, `warning` fails
  only under `--strict` or `check.fail_on: warning`, `info` and waived findings never
  fail, and a finding with no severity counts as an error. No shipped rule or
  detector produces an empty severity, so no existing run changes outcome. (#21)
- **Scaffolded Go code and verikt itself use `go.yaml.in/yaml/v3`** instead of
  `gopkg.in/yaml.v3`. (#12)

### Removed

- **`scaffold.CheckRequiredFeatures`.** Nothing called it, and its message suggested a
  `--go-version` flag that does not exist. `EnforceRequiredFeatures` is what
  `verikt new` and `verikt add` use. (#30)

- **Windows release archives.** (#11)
- **`verikt setup` from the Homebrew formula's install and from the install script's
  default run.** The formula prints a reminder instead; the script runs it only with
  `--setup`. (#8, #11)
- **`.cursorrules` as the Cursor output**, replaced by `.cursor/rules/verikt.mdc`. (#13)

## [0.2.2] — 2026-08-15

Found by dogfooding on a real project. Three false positives, all at error
severity, so each failed a build — and none could be fixed in the reporting
project's code.

### Changed

- **`sql_concatenation` is warning severity, not error.** It reads string
  literals, so it cannot know a match is SQL. Heuristic detectors now ship at
  warning and earn error severity by demonstrating precision on real code
  (INV-005); raise it with `severity_overrides` if you want it blocking.

### Fixed

- **`sql_concatenation` no longer fires on English prose.** It uppercased every
  concatenated string and matched `"SELECT "`, `"DELETE "`, `"FROM "` as
  substrings, so a variable named `where` and a sentence containing "delete the
  block" produced two findings in a module with no database, no driver and no
  query. A finding now requires evidence the file deals with SQL: a database
  import, a query-executing call, or a literal written as SQL conventionally is
  — upper-case keywords in statement order. `"SELECT * FROM orders WHERE id="`
  is a query; `"select the rows from "` is a sentence.
- **`nil_map_write` no longer fires when the map's address is taken.**
  `json.Unmarshal(data, &cfg)` allocates the map, so the write that follows is
  safe — it was reported at error severity, and the suggested remedy would have
  been a redundant `make()`.
- **`sql_concatenation` judges the expression, not the file.** The evidence check
  was file-scoped, so one genuine query literal held as data made every unrelated
  concatenation in that file suspect: an audit tool reported
  `id + ": absent from canonical inventory"` as SQL injection. Findings across the
  corpus fell from 17 to 2, and both survivors are in a real database file.
- **Nested modules are no longer analysed as part of the parent.** A directory
  with its own `go.mod` is a different project, and its packages belong to that
  module's import path — but the walk went through the boundary and reported
  them as orphan packages under a path derived from the parent module, which
  does not exist. Config lookup already stopped there; the analysis did not.
- **`PROXY RULES (0 valid, 0 invalid, 0 stale) ✓ All proxy rules pass`** printed
  a green tick for checks that do not exist. A test asserted that tick.

### Added

- **Generated files are not analysed.** A file carrying Go's
  `// Code generated ... DO NOT EDIT.` marker before its package clause is
  skipped, as every Go analysis tool does. Across seven real repositories, 61% of
  all findings — 76 of 126 — were in generated code, almost all mockery mocks,
  and regenerating restores every one of them.
- **`scripts/corpus-audit.sh`** runs the detectors across real repositories and
  reports every finding with the line that produced it, flagging any detector
  whose findings cluster in one directory. Repositories are copied and the copy
  analysed; the originals are never written to (ADR-012).
- **`verikt false-positive`** produces a bug report for a finding that should not
  have fired, including the code it fired on. A false positive is a defect, not
  something to waive: waiving hides it for you and leaves it for everyone with
  the same shape of code. One project reworded English error messages to stop a
  detector firing.
- **INV-005 — a detector establishes evidence, not shape.** All three false
  positives shared a structure: the detector matched a shape and never asked
  whether the risk it names was reachable.
- **The restraint fixture is seeded from real code.** The invented version caught
  none of these three. A fixture written from imagination only covers the false
  positives its author already pictured.

## [0.2.1] — 2026-08-15

A false-positive fix. No configuration change is required, and nothing that
passed 0.2.0 fails here — `verikt check` reports strictly less.

### Fixed

- **`global_mutable_state` no longer reports lookup tables.** An unexported
  package-level variable that nothing writes to is not global mutable state. Go
  has no const map or const slice, so `var x = map[K]V{...}` is the only way to
  express a table — reporting it named a construct the language requires and
  prescribed dependency injection, which makes a static table worse. On this
  repository the check fired 22 times and 21 were tables nothing ever wrote to.

  An exported variable is still reported whatever the file shows: another package
  can write to it and the analysis sees one file at a time. Mutation — assignment,
  index assignment, `delete`, or `append` assigned back — is still reported.

  The trade is deliberate. A table mutated from a sibling file in the same package
  is now missed. A detector that is wrong most of the time is worth less than one
  that occasionally misses, because the first teaches you to skim the section it
  appears in.

- **A dead exported `KnownDetectors` slice is removed** from `internal/rules`. It
  duplicated the detector registry, was read by nothing, and being exported left
  it writable by any importing package. It was the one true finding among that
  detector's 22, and deleting it was the fix.

### Added

- **A restraint fixture** (`internal/engineclient/testdata/detector-restraint`):
  code written the way a careful engineer writes it, where every detector must
  stay silent. Any finding fails the build.

  Detection was already guarded — a fixture asserts all 14 detectors fire — and
  restraint was not, so a detector could grow louder indefinitely and no test
  objected. That asymmetry is how a detector came to be wrong 21 times in 22.
  Verified by reverting the fix above: the gate fails with the false positives
  named.

## [0.2.0] — 2026-08-15

Fixes an external audit of 0.1.0 (8 findings, all reproduced) and the parity gaps that
surfaced while fixing them — cases where the Go and Rust implementations disagreed and
nothing detected it. Seven breaking changes; read *Upgrading* first.

### Upgrading from 0.1.0

**`verikt check` now requires the engine.** For Go projects it fails with
`analysis engine unavailable` where it previously fell back to a second, divergent
implementation. Released binaries embed the engine, so this affects builds from source
that skipped the engine build — see `CONTRIBUTING.md`.

Two further changes move the exit code in **opposite** directions, so a pipeline can newly
pass or newly fail without any change to your code:

- **Warnings no longer fail `verikt check`.** Only error severity does. If you relied on
  exit 1 for warning-level findings, count them from the JSON:
  `jq '[(.violations // [])[], (.anti_patterns // [])[], (.proxy_rules.violations // [])[]] | map(select(.severity!="error")) | length'`.
  To *gate*, use `jq -e '.result == "pass"'` — selecting on severity across the two
  top-level arrays misses proxy-rule violations, stale rules and decision gates, all
  of which fail the check.
- **Error-severity anti-patterns now fail again on the default path.** `sql_concatenation`,
  `swallowed_error` and `domain_imports_adapter` were reported as warnings whenever the
  embedded engine resolved. A repository containing them will start failing. These are
  real findings — SQL injection, discarded errors, inverted dependencies — so fix them, or
  waive them with `severity_overrides` in `verikt.yaml`, which now covers anti-patterns
  and requires a reason.
- **Stale proxy rules now fail.** A rule whose `scope` matched no files never ran, so
  reporting it as a pass hid broken rules. A rule that ran across its scope and found
  nothing is passing — that case was briefly reported as stale during development and is
  covered by a Go/Rust parity test.
- **A path verikt cannot read now fails the check.** Unreadable directories and source
  files are reported as `unreadable_path` at error severity: the tool cannot vouch for what
  it did not read, and reporting nothing was indistinguishable from reading it and finding
  nothing. If a path in your tree is legitimately unreadable, waive it with a reason in
  `severity_overrides`, or exclude it with `check.exclude`.
- **A failing engine no longer falls back to the Go grep implementation** for proxy rules.
  Where the engine is present but errors, `verikt check` now fails instead of quietly
  producing findings from a second implementation. Where no engine exists for your platform
  at all, the Go implementation still runs and the output says so.
- **`max_lines` counts differently, so which functions are flagged changes.** A function
  with exactly `max_lines` lines in its body was previously reported as one line over and
  failed; it now passes. Expect slightly *fewer* function-length findings, and if you
  ratchet a debt count, re-measure before comparing.

Three need a config or tooling change:

- **JSON consumers:** `anti_patterns[]` keys are lowercase (`severity`, not `Severity`).
  The document carries `schema_version: 2`; check it before parsing. `violations[]`,
  `anti_patterns[]` and the new `waived[]` are always present and always arrays.
- **Test fixtures and generated code:** the engine no longer analyses `testdata/`,
  matching the Go toolchain. If you keep analysable code there, pass that directory as the
  project root. For generated code, use `check.exclude` — it now filters every finding
  category, not just orphan packages.
- **Monorepos:** `verikt.yaml` is no longer inherited across a directory with its own
  `go.mod` or `package.json`. Nested modules need their own config.

Contributors: the website builds with Bun (`bun install` in `website/`), and toolchains
are pinned in `.mise.toml` — run `mise install`. See `CONTRIBUTING.md`.

### Changed — breaking
- **`verikt check` requires the embedded Rust engine for Go projects.** The Go duplicates of the engine's analysis are deleted (~960 lines). ADR-006 specified the Rust engine as a "clean replacement of `go/ast` analysis (no fallback — clean cut)"; the migration never removed the Go side, so both shipped and disagreed silently — most seriously by downgrading a SQL-injection finding to a warning. Where the engine is unavailable, `check` now fails with a clear error instead of producing different findings. `verikt analyze` is unaffected: its architecture and convention detection are Go-side and have no Rust equivalent (ADR-011).
- **`anti_patterns[]` in `verikt check --output json` uses lowercase keys** (`name`, `category`, `severity`, `file`, `line`, `message`) instead of Go field names. `violations[]` already used lowercase, so consumers had to handle both spellings. The document now carries `schema_version: 2` — check it before parsing.
- **Anti-pattern severities are honoured on the Rust engine path.** The engine stamped every finding with the requesting rule's severity, so `sql_concatenation`, `swallowed_error` and `domain_imports_adapter` were warnings on the default path and errors on the Go fallback. They are errors again: a SQL-injection finding now fails CI where it previously did not.
- **A stale proxy rule fails `verikt check`.** A rule whose `scope` matched no files never ran, so reporting it as a pass hid broken rules. With the scope fix below, rules that silently matched nothing will start failing.
- **`verikt check` and `verikt guide` reject unknown capabilities.** A typo in the `capabilities:` list was accepted silently and rendered into the generated guide as though it were real.
- **Configuration lookup stops at project boundaries.** `verikt.yaml` is no longer inherited across a directory holding its own `go.mod` or `package.json`. A nested module needs its own config.
- **The docs site builds with [Bun](https://bun.sh).** `package-lock.json` is replaced by `bun.lock`; run `bun install` in `website/`.

### Fixed
- **`verikt guide` no longer destroys existing Claude Code hooks.** Each hook event was assigned outright, so a project with its own `PostToolUse` or `SessionStart` hook lost it on every run. Entries are merged and deduplicated, `settings.json` is only rewritten when it actually changes, and `--target all` now writes only the agents a project uses instead of leaving `.cursorrules`, `.windsurfrules` and a copilot file behind.
- **The engine skips `testdata` directories**, matching the Go toolchain. Fixtures contain anti-patterns deliberately, so the engine reported them as real findings while the Go path — which never sees testdata — did not.
- **`check.exclude` applies to every finding**, not only orphan-package detection. Anti-patterns, function metrics, structure and naming findings were reported for excluded paths regardless — including test fixtures, which contain the anti-patterns the detectors look for on purpose and which the Go toolchain excludes from builds.
- **Warnings are no longer printed with the failure marker.** A run that exits 0 could display dozens of apparent failures, because every finding used `✗` regardless of severity.
- **Proxy rules ran against nothing under the default `--path .`** — scope expansion matched the walk root against its own hidden-directory guard and skipped the whole tree, so every rule reported "scope matches 0 files". They only worked with an absolute `--path`.
- **Declared components are enforced again.** Dependency checks keyed `may_depend_on` on a guessed layer name rather than the declared component, so a component named `adapter` where the heuristic guesses `adapters` was exempt from all dependency enforcement (ADR-010).
- **The exit code matches the documentation.** `--help` promised "error-severity violations" while the gate counted warnings: one warning-level `god_package` made exit 0 unreachable.
- **`--output json` returns the exit code it reports.** The JSON branch returned as soon as it had printed, so a document reading `"result": "fail"` still exited 0 — and every CI example writes JSON to a file, so a pipeline gating on the exit code passed on exactly the runs that found something.
- **`violations[]` and `anti_patterns[]` are always present in the JSON output.** They carried `omitempty`, so a passing project emitted neither key and the gate published in these notes died with `jq: Cannot iterate over null` — on precisely the projects that were clean. verikt's own debt ratchet had the same defect.
- **`severity_overrides` applies to anti-patterns.** They were the one exempt category, while these notes told users to scope newly-failing findings with exactly that key. A waiver requires a reason, and waived findings are still reported — in a `WAIVED` section and the `waived[]` array — so an accepted decision is visible without blocking, rather than silently absent.
- **`orphan_package` findings carry a project-relative path.** `file` held the full import path, so no path-scoped feature could ever match one: `check.exclude`, `severity_overrides` paths, `--staged` and `--diff` all silently skipped them.
- **`check.exclude` matches whole path segments.** `gen/**` compiled to `strings.Contains(path, "gen")`, so excluding generated code also dropped every finding under `internal/agent` — SQL injection included — and still printed "All checks pass". Use `**/testdata/**` for "at any depth"; a bare `testdata/**` is anchored at the project root.
- **`domain_imports_adapter` matches below the module root.** It searched raw import paths for `/infra`, `/adapter` and similar, so every first-party import in a module named `github.com/acme/infra-tools` was an error-severity finding, and a third-party `handler-kit` counted as the project's handler layer.
- **`nil_map_write` tracks allocation per function.** One `m := make(map…)` anywhere in a file suppressed every nil-map bug elsewhere in it, and `m`, `result` and `cache` are exactly the names that repeat. Grouped declarations (`var a, b map[string]int`) now register every name.
- **`type_assertion_without_ok` counts both sides of an assignment.** `s, n = v.(string), g()` has two targets but is not the comma-ok form, and was treated as safe.
- **TypeScript excludes test files** (INV-004), which only the Go path had received: `src/domain/user.test.ts` importing `../infrastructure/db` failed the check. The `--staged` file list applied no exclusions at all.
- **A TypeScript engine failure is no longer reported as a pass.** The error was discarded, so on the one language where the engine is optional a crash was indistinguishable from a clean project.
- **`--rule` with an unknown ID fails instead of passing.** A typo, or a rule since renamed or deleted, filtered every rule away and then printed "All proxy rules pass" and exited 0 — a pipeline pinned to it would keep passing while enforcing nothing.
- **Proxy grep rules skip `testdata/` and `_`-prefixed directories**, as the Go and TypeScript collectors already did. The same fixture directory was invisible to every detector and visible to every proxy rule, so a fixture holding a deliberate `fmt.Sprintf("SELECT ...")` failed the build at error severity.
- **The embedded engine is extracted atomically.** It was written straight to its final path while the existence check treated any file as ready, so a concurrent process could exec a truncated binary. The content-addressed cache makes this the common case rather than a rare one: every engine change forces a fresh extraction, and `go test ./...` runs the packages that need it in parallel.
- **`max_lines` counts the lines in a function body.** The body node spans the opening brace row to the closing brace row and one of those rows was counted as code, so a function with exactly 50 lines in it was reported as 51 and failed a limit it met. `max_lines: 50` now means a body may be up to 50 lines, and the number in the message is the number a reader counts. This removed one false finding from verikt's own debt baseline (69 → 68).
- **`max_return_values` counts return values, not commas.** A single return value whose type contained commas was counted once per comma: `func() func(a, b, c int, d, e string) error` was reported as 5 return values, and `Result[string, error]` as 2. The check enumerated the type kinds it recognised and counted commas in the text for anything else, which could never be complete; a multi-value return is the one case wrapped in a parameter list, and everything else is a single type.
- **A failing engine is no longer answered by the Go grep implementation.** `RunRules` caught any engine error and quietly ran the second implementation instead — the two had already been shown to disagree, so the findings a user saw depended on whether the engine happened to work, with nothing to say which had run. That is what `ErrEngineRequired` exists to prevent, and its own doc comment described this situation while proxy rules kept doing it. Where no engine exists at all the Go implementation still runs, and the run now says so.
- **An unreadable path is reported instead of silently emptying the result.** A permission error aborted the orphan-package walk and the caller then discarded every finding, so one unreadable directory anywhere under the project root turned that detector off completely and printed a clean tree. Unreadable paths are now error-severity findings (`unreadable_path`) from a dedicated walk that runs for every language and needs no `go.mod` — the engine's own walkers discard read errors silently, so nothing else was looking. Waivable with a reason like any other finding, and `check.exclude` is honoured. Source files are opened as well as directories walked: a file that exists and is listed but cannot be read is the one case a directory walk cannot see, because only the *read* fails — inside the engine, which discards it.
- **The engine's per-module summaries are combined.** Each module emits its own `CheckComplete` and the client kept only the last, despite the engine's own comment saying the client merged them. A request carrying grep rules alongside another rule type lost one module's `rule_statuses` entirely — and the proxy-rule path reads exactly that field.
- **`verikt check --diff <ref>` reports findings again.** The ref was passed after `--`, which makes git read it as a pathspec: it matched nothing, and every finding was then filtered away leaving exit 0 — so `--diff main`, documented as the way to adopt verikt on an existing codebase, passed unconditionally. The comparison is now against the merge base, and an unresolvable ref is an error rather than an empty file list.
- **`--staged` filters detector findings too**, not only proxy rules, so the pre-commit hook the command suggests no longer fails on unstaged code.
- **Flag combinations that run no checks are rejected.** `--detectors --rule x` skipped the detectors and the proxy rules and exited 0.
- **Waived proxy-rule findings are reported**, like every other waived finding, instead of vanishing behind "All proxy rules pass".
- **Glob patterns with `**` anywhere in them work.** `internal/**/testdata/**`, `src/**/*_test.go` and `internal/gen/**/*.go` silently matched nothing, as did a trailing slash and a bare directory name, so a `severity_overrides` waiver written that way quietly did nothing. Rule scopes and `verikt.yaml` now share one matcher, so the same pattern string means the same thing in both — and a scope with two `**` segments is no longer reported stale.
- **The Go grep fallback and the engine walk the same files.** The Go path skipped only `vendor` and `node_modules` while the engine also skipped `testdata`, `target` and `_`-prefixed directories, so the two produced different findings for identical input.
- **A malformed environment value is an error.** `HTTP_PORT=eighty-eighty` was silently ignored, leaving the service on whatever port the file named. Every bad value in one run is reported together, and every field the generated `config.yaml.example` documents is now actually read.
- **`mailpit` generates code that compiles.** Its bootstrap partial declared an email provider nothing consumed, so any project including it failed with "declared and not used". The provider is constructed where the application sends mail; the compilation matrix now covers `mailpit` and `i18n`.
- **Released binaries embed one engine, not four.** `//go:embed bin` is what lets a fresh clone compile before any engine exists, but the release workflow stages all four platform engines for a single parallel GoReleaser run, so every published artefact carried every engine — 17.4 MB per artefact of payload the target platform cannot execute.
- **Symlinked directories are skipped in the Rust engine** (INV-002). None of its three walkers checked, and `path.is_dir()` follows symlinks, so it read files outside the project and could recurse forever on a cycle.
- **Test files no longer produce dependency violations.** The engine's import graph included `_test.go` files while the Go implementation excludes them, so a test crossing a layer boundary to exercise it was reported as a violation.
- **`verikt add --dry-run` exists.** It was documented in `--help` but never registered, so the documented example failed with `unknown flag`.
- **`verikt analyze` reports packages no component claims.** Only `check` knew about the condition, so `analyze` looked cleaner than the code was.
- **Testing conventions come from real test files.** `packages.Load` runs with `Tests` disabled, so no `_test.go` reached the detector and it reported "test files 0/N" for every project. Counting `.Run(` calls in production code also labelled projects with zero tests as `table-driven`.
- **`guessLayer` recognises `/core`**, matching `isDomainPackage`; projects naming their domain package `core` were reported as `unrecognized`.
- **The embedded engine cache is content-addressed.** It was keyed on a hand-maintained version constant, so changing the engine without bumping it left users running the previously extracted binary — silently, and indistinguishably from a successful upgrade. Stale directories are pruned.
- **`middleware.Recoverer` is the outermost middleware** in the scaffolded chi router. Registered seventh, it left tracing, logging and security headers outside its recover boundary, where a panic kills the process.
- **The `naked_goroutine` remedy names the panic consequence.** It recommended `errgroup`, which propagates panics rather than recovering them, so following the advice still crashed the process.
- **`verikt setup` honours `CLAUDE_CONFIG_DIR`**, so Claude Code profile aliases no longer detect and write to the wrong profile.

### Added
- **The `platform` config layer reads the environment.** The generated loader read a committed YAML file and nothing else, so a project whose only real setting was a credential had two honest options: commit the secret, or stop using the config layer. Configuration now comes from defaults in `config.Default()`, then the file, then the environment, in that order — defaults are established before the file is read, so a value the file sets is never overwritten by a default it did not ask for. Credentials (`MYSQL_DSN`, `POSTGRES_URL`, `REDIS_PASSWORD`) are tagged `yaml:"-"` and the decoder runs with `KnownFields(true)`, so a secret written into the committed file is refused with the offending line rather than accepted silently. `config.yaml.example` no longer ships literal passwords. No new dependency: variables are read with `os.LookupEnv`, so an unset one leaves the file's value alone.
- **A `verify` target in the `makefile` capability** — build, test, lint and `verikt check` behind one command a developer and a CI pipeline can both invoke.
- **`nil_map_write` and `type_assertion_without_ok` detectors** — the two ways idiomatic-looking Go panics in production. Implemented in both Go and the Rust engine; `nil_map_write` is an error, `type_assertion_without_ok` a warning.
- **verikt governs itself** — a root `verikt.yaml` describing the real component structure, and a CI job that runs `verikt check` on this repository. It gates on error severity, and ratchets the warning-level count against `.github/verikt-debt-baseline` so debt cannot grow unnoticed.
- **`domain_imports_adapter` and `mvc_in_hexagonal` in the Rust engine.** Both were Go-only, and engine results replace the Go ones wholesale, so neither architecture detector ran for anyone whose engine resolved. Tests now fail when detector sets or severities diverge between the two implementations.
- **CI for the Rust engine** — `cargo fmt --check`, `cargo clippy -D warnings`, `cargo test`. It is the default analysis path and had none.
- **`.mise.toml`** pinning Go, Rust and Bun to the versions CI uses, with `build-engine` and `check-engine` tasks. The embedded binary is gitignored, so a fresh clone has nothing to embed until built.
- **INV-004** — detectors never see test files.
- A guard that fails when help text documents a flag that is not registered.

## [0.1.0] — 2026-03-23

First public release of verikt. Previously developed as "archway" — renamed to verikt as part of the dikta platform (diktahq).

### Added
- **Go language provider** — 63 capabilities across 10 categories (transport, data, resilience, patterns, security, observability, infrastructure, quality, platform, frontend). 4 architecture patterns: hexagonal, layered, clean, flat.
- **TypeScript/Node.js provider** — 39 capabilities across data, resilience, security, patterns, and infrastructure. Two architectures: hexagonal and flat. HTTP framework choice: Express, Fastify, or Hono.
- **Rust analysis engine** — tree-sitter-based import graph analysis for Go and TypeScript. Embedded via `//go:embed`, extracted to user cache on first run. Protobuf communication over stdin/stdout. Cross-compiled for darwin-arm64, darwin-amd64, linux-arm64, linux-amd64.
- `verikt new` with interactive wizard and `--no-wizard` mode.
- `verikt add` for adding capabilities to existing projects.
- `verikt check` with 11 AST-based detectors (dependency violations, anti-patterns, function metrics, structure checks). Powered by Rust engine import graph.
- `verikt guide` generating architecture context for Claude Code, Cursor, Copilot, and Windsurf. Includes governance checkpoint validated by EXP-10.
- `verikt init` — single onboarding entry point. Detects greenfield (empty directory → scaffold wizard) vs brownfield (existing code → analyze + map or bubble context).
- `verikt analyze` for detecting architecture patterns in existing codebases.
- `verikt setup` for registering with AI agents. Installs skills globally, locally, or both.
- `/verikt:init` skill for Claude Code with `[n/6]` progress indicators.
- Smart suggestions, capability warnings, feature-flag template engine, proxy rules, decision gates.
- **Drizzle ORM** as alternative to Prisma for TypeScript postgres and mysql capabilities.
- **Squirrel** query builder and **sqlc** capabilities for Go.
- Node.js version-gated features via `features.yaml`. Default Node version: 22 (Active LTS).
- Website with Starlight docs, 10 experiments, glossary, capability pages, architecture comparisons.
- `brew install diktahq/tap/verikt` distribution.
