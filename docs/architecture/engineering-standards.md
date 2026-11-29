# ARIMA Engineering Architecture Standards

**Status:** Proposed engineering standard; implementation status must be evidenced independently.  
**Scope:** Go modular-monolith ERP core, PostgreSQL persistence, separate outbox worker, React/Vite web client, OIDC identity, OpenAPI/Protobuf contracts, and policy-controlled AI integrations.

## Normative language

- **MUST / MUST NOT** identifies a mandatory security, data-integrity, compatibility or release invariant. A deviation requires an explicit, approved ADR and compensating controls; a PR description alone is insufficient.
- **SHOULD / SHOULD NOT** identifies the default engineering practice. A deviation is acceptable only when its rationale, trade-offs and verification are documented in the relevant PR or ADR.
- **MAY** identifies an optional technique that is appropriate only when the stated capability or workload exists.
- **CONDITIONAL** requirements apply only when the named feature, infrastructure or operational responsibility is present. They do not imply that the capability is currently implemented.
- Where a requirement is conditional, its trigger and required evidence must be stated. If a rule conflicts with a higher-priority security, tenant-isolation or data-integrity invariant, the higher-priority invariant governs.

## 1. Governing principles

1. Correctness, tenant isolation, auditability and recoverability precede throughput optimizations.
2. PostgreSQL owns authoritative business state, audit history, idempotency outcomes and the transactional outbox. External systems and AI components never become authorities for ERP commits.
3. Preserve the modular monolith until measured scale, security isolation, release independence or operational ownership justifies a service boundary.
4. Prefer explicit contracts, typed errors, bounded resources, deterministic behavior and observable state transitions.
5. Every production-readiness claim requires reproducible evidence. A passing build is not proof of runtime or operational readiness.
6. Add infrastructure, dependencies and abstraction only when they solve a demonstrated requirement.

## 2. Software architecture and structure

### Modularity, cohesion and coupling
- Organize Go packages around business capabilities and stable domain boundaries, not generic technical layers alone.
- Keep each package cohesive; expose the smallest public API needed by callers.
- Avoid cyclic imports and cross-domain writes. Cross-domain behavior goes through application services or explicit contracts.
- Keep HTTP handlers thin: parse, authenticate, validate transport shape, invoke application behavior, map typed outcomes to HTTP.

### Abstraction, encapsulation and dependency direction
- Domain rules must not depend on HTTP, PostgreSQL drivers, OIDC SDKs, AI SDKs or hosting-provider APIs.
- Define interfaces at the consumer boundary; inject concrete adapters at composition roots.
- Do not create interfaces for every struct or wrap a dependency without a testability, isolation or substitution reason.
- Keep constructors explicit and fail startup on invalid required configuration.

### Architecture style and service boundaries
- The default is a modular monolith with a separately runnable outbox worker built from the same codebase/image.
- Apply hexagonal boundaries where external I/O exists: domain/application ports, infrastructure adapters.
- Do not split services merely to mirror packages. Extraction requires measured independent scaling, fault isolation, security boundary, ownership or release cadence benefits and a documented operational-cost analysis.
- Do not introduce brokers, Redis, Celery, Kubernetes or distributed coordination without a concrete workload and operational owner.

### APIs, contracts and communication
- OpenAPI 3.1 defines public HTTP contracts; Protobuf defines gRPC contracts where gRPC is actually used.
- Keep transport semantics aligned; run compatibility and generated-artifact checks before publishing.
- Version breaking changes explicitly; define pagination, filtering, error envelopes, idempotency and concurrency semantics.
- Prefer synchronous request/response for bounded reads and commands. Use asynchronous delivery for external side effects and long-running work.
- Treat event schemas as versioned contracts with stable event IDs, tenant scope, timestamps, causation/correlation IDs and explicit delivery semantics.

### Domain-driven design
- Establish bounded contexts around business capabilities as they are implemented: identity/tenancy, customer, sales, inventory, purchasing, accounting, payments and workflow.
- A context owns its invariants and write model. Other contexts must not update its tables directly.
- Do not claim a domain is implemented because a generic API contract or placeholder package exists.

## 3. Data engineering and persistence

### Data ownership and modeling
- PostgreSQL owns authoritative business records, audit history, idempotency outcomes and the transactional outbox.
- Model tenant ownership explicitly and include tenant scope in keys, constraints, indexes and queries where applicable.
- Use normalized relational models for transactional facts; introduce denormalized projections only for measured read needs and define their rebuild/reconciliation path.
- Use exact numeric types for money and quantities; never use floating point for financial amounts.

### Transactions and concurrency
- Keep each business mutation and its required audit, idempotency result and outbox record in one database transaction.
- Define invariants before choosing isolation levels. Use constraints and conditional writes as the first line of defense.
- Use optimistic concurrency with expected-version checks for mutable resources; return a typed conflict when the version/state changed.
- Use row locks only where the invariant requires serialization; keep lock order consistent and transactions short.
- Test concurrent duplicate requests, competing updates, rollback behavior and tenant-crossing attempts against PostgreSQL.

### Isolation, RLS and roles
- Derive tenant identity from verified authentication and trusted membership, never from an untrusted request body/header.
- Keep forced row-level security enabled for tenant tables. Runtime API and worker roles must be least-privileged and must not have SUPERUSER or BYPASSRLS.
- Separate migration identity from API and worker identities. Runtime processes do not apply DDL at startup.
- Test RLS with the actual runtime roles, including missing tenant context and attempts to access another tenant's rows.

### Schema evolution and query performance
- Migrations are ordered, reviewed, forward-compatible where possible, and tested from both empty and previous supported schemas.
- Prefer expand/migrate/contract for changes that must coexist with old and new application versions.
- Add indexes from observed query plans and workload patterns; validate selectivity, write amplification and index size.
- Use bounded result sets, stable pagination and explicit query timeouts. Inspect slow queries and EXPLAIN (ANALYZE, BUFFERS) in representative environments.
- Replication, partitioning and sharding are not defaults. Introduce only after measured capacity or availability requirements, with consistency, failover and recovery procedures.

### Cache and change propagation
- Do not cache authoritative financial or authorization decisions without an explicit invalidation/consistency contract.
- The transactional outbox is the current durable change-publication mechanism. Do not dual-write PostgreSQL and a remote broker in a request transaction.
- CDC, replicas and read models require a named consumer, replay strategy, lag monitoring and reconciliation procedure.

## 4. Concurrency and distributed systems

- Keep API request work bounded; use Go contexts for cancellation and propagate deadlines to database and network calls.
- Distinguish concurrency from parallelism; use goroutines only with clear ownership, cancellation and bounded resource use.
- Protect shared mutable state with synchronization or eliminate shared mutation. Run race-enabled tests for concurrent code.
- Avoid lock cycles; define a consistent lock acquisition order and bounded transaction duration.
- Assume network calls can time out after the remote side has completed. Use idempotency keys and stable event IDs to make retries safe.
- Retry only transient failures, with bounded exponential backoff and jitter; never retry validation, authorization or permanent contract failures.
- The outbox worker must use leases/claiming, bounded batches, lease expiry recovery, delivery timeouts, retry limits and dead-letter visibility.
- At-least-once delivery is expected across the outbox boundary; consumers/receivers deduplicate by event ID. Do not claim exactly-once network delivery.
- Preserve per-aggregate ordering only where business invariants require it; define partition/sequence semantics explicitly.
- Apply backpressure through bounded concurrency, queue age/size limits and load shedding. Do not allow unbounded goroutine, request or retry growth.
- Distributed locks, consensus, sagas and distributed transactions are not introduced until a workflow genuinely crosses independent transactional authorities. Prefer local ACID transactions plus outbox.

## 5. Performance, scalability and resilience

- Measure request latency (including p95/p99), throughput, error rate, queue age, database pool wait, saturation and resource use.
- Optimize demonstrated bottlenecks, not hypothetical ones. Track query plans, connection-pool utilization and worker delivery latency.
- Set explicit budgets for request deadlines, database calls, outbound HTTP, worker execution and shutdown.
- Use bounded connection pools and separate API/worker pool budgets so background work cannot starve interactive requests.
- Health endpoints distinguish process liveness from dependency readiness. Readiness must fail when required dependencies cannot support traffic.
- Graceful shutdown stops accepting work, drains within a deadline, releases leases safely and closes resources.
- Isolate failures with timeouts and bounded worker concurrency. Circuit breakers/bulkheads are added only for a dependency with demonstrated cascading-failure risk.
- Define RPO/RTO, backup retention, restore verification and recovery ownership before production.
- Load, stress and fault-injection tests must state workload shape, environment, thresholds and observed results. Do not infer capacity from unit tests.

## 6. Delivery, runtime and observability

### Build and release
- CI validates Go formatting/vetting/tests, race tests where relevant, PostgreSQL integration, migrations/RLS/role assertions, frontend typecheck/build, contract compatibility, container build and security scans.
- Pin toolchains and action dependencies; produce reproducible, traceable artifacts with source SHA and image digest.
- Build and validate supported AMD64/ARM64 images. PR validation must not publish release artifacts.
- Deploy only reviewed immutable digests through protected environments. Preview/validation and deploy permissions remain separate.
- Database migrations are a separately reviewed operation; application startup must not silently mutate schema.
- Rollback must account for schema compatibility and data writes. Prefer roll-forward for irreversible changes; never run destructive down migrations automatically.

### Runtime and configuration
- Run API and worker as separate processes with least privilege, explicit health checks and independent resource budgets.
- Keep worker health private; expose only intended API ingress.
- Separate non-secret configuration from secrets. Runtime credentials belong in the hosting secret manager, not CI payloads, source, logs or command arguments.
- Feature flags must have an owner, safe default, expiry/review and observable activation state.

### Observability and SLOs
- Emit structured logs with request, trace, tenant-safe correlation and event identifiers; never log tokens, secrets or unnecessary customer data.
- Instrument HTTP, database and worker paths with metrics and distributed traces. OpenTelemetry is the preferred instrumentation standard when adopted; do not claim it is already deployed without evidence.
- Track API latency/error rate, readiness, DB pool saturation, outbox backlog/oldest age, delivery attempts, retries and dead-letter counts.
- Define SLIs/SLOs and error budgets from actual service expectations before using them as release gates.
- Alerts must identify actionable symptoms, severity, owner and runbook. Test alert delivery and recovery procedures.

## 7. Security engineering

- OIDC JWT validation must verify signature, issuer, audience, expiry and relevant claims; support signing-key rotation and fail closed on invalid identity.
- Authorization is enforced in the Go core for every operation. UI visibility and AI prompts are not security controls.
- Tenant scope is derived from verified identity plus trusted membership; enforce it in application queries and PostgreSQL RLS.
- Apply least privilege to GitHub Actions, database roles, runtime processes, deployment identities and provider credentials.
- Store secrets in approved secret managers; rotate exposed credentials and never copy secret values into Notion, GitHub issues, logs or build artifacts.
- Validate input at boundaries, use parameterized SQL, bound payload sizes and reject unknown/invalid state transitions.
- Use TLS with certificate and hostname verification for production database and outbound service connections.
- Separate tenant data, audit access and support/operator privileges. Sensitive administrative actions require explicit authorization and audit.
- Scan dependencies, containers and generated artifacts; pin actions/dependencies, produce SBOM/provenance where supported, and define vulnerability remediation SLAs.
- Treat webhook payloads, retrieved documents, model output and tool results as untrusted data.

## 8. AI agent engineering

- AI is an untrusted proposal/decision-support caller, never the authority for tenant scope, policy, approvals, financial calculations or database commits.
- Define typed tool/action schemas with strict validation, size limits, explicit allowlists and versioned contracts.
- Context assembly must minimize data, enforce tenant authorization before retrieval, preserve provenance and label untrusted instructions/data.
- Context compaction and memory must retain task state, constraints, source references and unresolved work; never convert unverified model summaries into authoritative records.
- Use explicit state machines for proposal, validation, policy evaluation, approval, execution and terminal outcomes. Persist state and support safe resume where long-running workflows require it.
- Planning/task graphs must declare dependencies, bounded retries, deadlines and compensation behavior. Subagents inherit the same permission boundaries and cannot grant themselves authority.
- MCP/tool execution must use scoped credentials, allowlisted tools, validated arguments, timeouts and auditable actions. Treat tool output as data, not instructions.
- Sandbox untrusted code and file operations; deny network/host access unless explicitly required and policy-authorized.
- High-impact actions require policy evaluation and, where configured, independent human approval with separation of duties and expected-version checks.
- Persist the domain mutation, idempotency result, audit record and outbox event atomically after all authorization/policy/approval/version checks pass.
- Trace agent runs with model/version, prompt/template version, tool calls, policy decisions, latency, token/cost usage and outcome while redacting sensitive data.
- Evaluate task success, tool correctness, policy adherence, tenant isolation, prompt-injection resistance, deterministic regression cases and recovery behavior.
- Use independent test oracles for critical outcomes; model self-evaluation alone is not proof.
- Retrieved text, user content, web pages and tool outputs cannot override system policy or tool permissions.

## 9. Required engineering evidence

A change is complete only when its relevant evidence is attached to the PR or release record:

- Architecture: package boundary rationale, dependency direction and ADR update for material decisions.
- Data: migration diff, RLS/role tests, transaction/concurrency tests and query-plan evidence when performance changes.
- API/events: contract diff, compatibility results, idempotency/error semantics and consumer impact.
- Async: retry, duplicate delivery, ordering, lease-expiry, dead-letter and recovery tests.
- Security: authn/authz, tenant-isolation, secret-handling and dependency/container scan results.
- Runtime: health/readiness, graceful shutdown, backup/restore and rollback evidence where applicable.
- AI: typed schema, permission matrix, injection tests, trace/eval evidence and independent verification for high-impact actions.
- Delivery: exact source SHA, workflow conclusions, artifact digest and protected-environment approval where deployment is involved.

## 10. Explicitly not assumed to exist

These are target engineering rules, not a claim that every capability is implemented. Do not mark microservices, brokers, cache layers, CDC, sharding, OpenTelemetry pipelines, SLO/error budgets, production backups/restore, complete ERP domains, approval UI, agent orchestration or AI eval infrastructure as delivered without repository and runtime evidence.

## 11. Change control

Material architecture changes require an ADR containing context, decision, alternatives, consequences, migration/rollback plan and measurable acceptance criteria. Update this standard and the corresponding tests/runbooks in the same focused change. Preserve existing data and unrelated project configuration.
