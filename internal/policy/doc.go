// Package policy provides deterministic, deny-by-default evaluation for
// typed ERP actions and approval separation-of-duties checks.
//
// The package is intentionally independent of HTTP, PostgreSQL, AI providers,
// and runtime configuration. A future action service must load policy rules
// from a trusted source, obtain permission evidence inside the tenant
// transaction, evaluate the decision, and persist the action/audit/outbox
// records atomically. Model output must never define or override policy rules.
package policy
