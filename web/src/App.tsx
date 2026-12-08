import { useCallback, useEffect, useMemo, useState } from "react";
import type { FormEvent } from "react";

type Session = { subject: string; email: string; email_verified: boolean; display_name: string };
type Organization = { id: string; slug: string; display_name: string; status: string; role: string };
type Customer = { id: string; external_id: string; name: string; email?: string; phone?: string; version: number };
type CustomerPage = { items: Customer[]; next_cursor: string };

class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "ApiError";
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetch(path, {
    ...init,
    credentials: "same-origin",
    cache: "no-store",
    headers
  });
  if (!response.ok) {
    const message = (await response.text()).trim();
    throw new ApiError(message || `Request failed (HTTP ${response.status})`, response.status);
  }
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

function cookie(name: string): string {
  const prefix = `${name}=`;
  const item = document.cookie.split("; ").find((part) => part.startsWith(prefix));
  return item ? decodeURIComponent(item.slice(prefix.length)) : "";
}

function csrfHeaders(): Record<string, string> {
  const token = cookie("arima_csrf");
  return token ? { "X-CSRF-Token": token } : {};
}

function newIdempotencyKey(): string {
  return crypto.randomUUID();
}

function App() {
  const [session, setSession] = useState<Session | null>(null);
  const [organizations, setOrganizations] = useState<Organization[]>([]);
  const [selectedTenant, setSelectedTenant] = useState("");
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [loading, setLoading] = useState(true);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [organizationName, setOrganizationName] = useState("");
  const [customerCode, setCustomerCode] = useState("");
  const [customerName, setCustomerName] = useState("");
  const [customerEmail, setCustomerEmail] = useState("");
  const [customerPhone, setCustomerPhone] = useState("");

  const selectedOrganization = useMemo(
    () => organizations.find((organization) => organization.id === selectedTenant) ?? null,
    [organizations, selectedTenant]
  );

  const loadCustomers = useCallback(async (tenantID: string) => {
    if (!tenantID) { setCustomers([]); return; }
    const page = await request<CustomerPage>("/api/v1/customers?limit=50", {
      headers: { "X-ARIMA-Tenant": tenantID }
    });
    setCustomers(page.items);
  }, []);

  const loadOrganizations = useCallback(async () => {
    const result = await request<{ items: Organization[] }>("/api/v1/tenants");
    setOrganizations(result.items);
    setSelectedTenant((current) => result.items.some((item) => item.id === current) ? current : (result.items[0]?.id ?? ""));
  }, []);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const current = await request<Session>("/api/v1/session");
        if (!active) return;
        setSession(current);
        const result = await request<{ items: Organization[] }>("/api/v1/tenants");
        if (!active) return;
        setOrganizations(result.items);
        setSelectedTenant(result.items[0]?.id ?? "");
      } catch (cause) {
        if (active && !(cause instanceof ApiError && cause.status === 401)) {
          setError(cause instanceof Error ? cause.message : "Could not load your workspace");
        }
      } finally {
        if (active) setLoading(false);
      }
    })();
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!session || !selectedTenant) { setCustomers([]); return; }
    let active = true;
    setWorking(true);
    request<CustomerPage>("/api/v1/customers?limit=50", { headers: { "X-ARIMA-Tenant": selectedTenant } })
      .then((page) => { if (active) { setCustomers(page.items); setError(""); } })
      .catch((cause: unknown) => { if (active) setError(cause instanceof Error ? cause.message : "Could not load customers"); })
      .finally(() => { if (active) setWorking(false); });
    return () => { active = false; };
  }, [session, selectedTenant]);

  async function createOrganization(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setWorking(true); setError(""); setNotice("");
    try {
      const organization = await request<Organization>("/api/v1/tenants", {
        method: "POST",
        headers: { ...csrfHeaders(), "Idempotency-Key": newIdempotencyKey() },
        body: JSON.stringify({ display_name: organizationName })
      });
      await loadOrganizations();
      setOrganizations((current) => current.some((item) => item.id === organization.id) ? current : [...current, organization]);
      setSelectedTenant(organization.id);
      setOrganizationName("");
      setNotice(`${organization.display_name} is ready. You are its owner.`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Organization registration failed");
    } finally { setWorking(false); }
  }

  async function createCustomer(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selectedTenant) return;
    setWorking(true); setError(""); setNotice("");
    try {
      await request<Customer>("/api/v1/customers", {
        method: "POST",
        headers: {
          ...csrfHeaders(),
          "X-ARIMA-Tenant": selectedTenant,
          "Idempotency-Key": newIdempotencyKey()
        },
        body: JSON.stringify({
          external_id: customerCode.trim(),
          name: customerName.trim(),
          email: customerEmail.trim(),
          phone: customerPhone.trim()
        })
      });
      await loadCustomers(selectedTenant);
      setCustomerCode(""); setCustomerName(""); setCustomerEmail(""); setCustomerPhone("");
      setNotice("Customer created successfully.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Customer could not be created");
    } finally { setWorking(false); }
  }

  async function signOut() {
    setWorking(true); setError("");
    try {
      await request<void>("/auth/logout", { method: "POST", headers: csrfHeaders() });
      setSession(null); setOrganizations([]); setCustomers([]); setSelectedTenant("");
      window.location.assign("/");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Sign out failed");
    } finally { setWorking(false); }
  }

  if (loading) {
    return <main className="auth-screen"><div className="auth-card"><div className="brand-mark">A</div><p role="status">Loading your secure workspace…</p></div></main>;
  }

  if (!session) {
    return (
      <main className="auth-screen">
        <section className="auth-card">
          <div className="brand-lockup"><span className="brand-mark">A</span><span><strong>ARIMA</strong><small>PRECISION OPERATIONS</small></span></div>
          <div className="eyebrow">BUSINESS OPERATIONS PLATFORM</div>
          <h1>One workspace for your business.</h1>
          <p>Sign in securely to manage your organization, customers and daily operations.</p>
          {error && <div className="alert error" role="alert">{error}</div>}
          <a className="primary-button login-button" href="/auth/login">Continue with secure sign-in <span aria-hidden="true">→</span></a>
          <div className="auth-foot">Protected by your organization’s identity provider.</div>
        </section>
      </main>
    );
  }

  return (
    <div className="erp-shell">
      <aside className="erp-sidebar">
        <a className="brand-lockup" href="#workspace" aria-label="ARIMA workspace home">
          <span className="brand-mark">A</span><span><strong>ARIMA</strong><small>PRECISION OPERATIONS</small></span>
        </a>
        <div className="nav-caption">WORKSPACE</div>
        <nav aria-label="Workspace navigation">
          <a className="nav-item active" href="#customers"><span aria-hidden="true">▤</span> Customers</a>
          <a className="nav-item" href="#organization"><span aria-hidden="true">▦</span> Organization</a>
        </nav>
        <div className="sidebar-bottom"><span className="environment-dot" /><span>Secure workspace</span><span className="env-tag">ERP</span></div>
      </aside>
      <main className="erp-main" id="workspace">
        <header className="erp-topbar">
          <div className="breadcrumb">Workspace <span>/</span> {selectedOrganization?.display_name ?? "Organizations"}</div>
          <div className="user-menu"><span className="user-avatar" aria-hidden="true">{(session.display_name || session.email || "U").slice(0, 1).toUpperCase()}</span><span className="user-email">{session.email || session.subject}</span><button className="text-button" type="button" onClick={() => void signOut()} disabled={working}>Sign out</button></div>
        </header>

        <section className="workspace-heading">
          <div><div className="eyebrow">BUSINESS WORKSPACE</div><h1>Good to have you here{session.display_name ? `, ${session.display_name.split(" ")[0]}` : ""}.</h1><p>Your customer records and organization operations, in one place.</p></div>
          {organizations.length > 0 && <label className="tenant-picker">CURRENT ORGANIZATION<select value={selectedTenant} onChange={(event) => setSelectedTenant(event.target.value)} aria-label="Select organization">{organizations.map((organization) => <option key={organization.id} value={organization.id}>{organization.display_name}</option>)}</select></label>}
        </section>

        {error && <div className="alert error" role="alert">{error}</div>}
        {notice && <div className="alert success" role="status">{notice}</div>}

        {organizations.length === 0 ? (
          <section className="setup-card" id="organization">
            <div className="eyebrow">GET STARTED</div><h2>Create your organization</h2>
            <p>Your organization is the secure boundary for its users, customers and business data. You’ll become its first owner.</p>
            {!session.email_verified && <div className="alert error" role="alert">Verify your email with your identity provider before creating an organization.</div>}
            <form className="inline-form" onSubmit={(event) => void createOrganization(event)}>
              <label htmlFor="organization-name">Organization name</label>
              <input id="organization-name" value={organizationName} onChange={(event) => setOrganizationName(event.target.value)} minLength={1} maxLength={160} required placeholder="e.g. Arima Trading Co." />
              <button className="primary-button" type="submit" disabled={working || !session.email_verified}>{working ? "Creating…" : "Create organization"}</button>
            </form>
          </section>
        ) : (
          <>
            <section className="metric-row" aria-label="Workspace summary">
              <article className="metric-card"><span className="metric-label">CUSTOMERS</span><strong>{customers.length}</strong><small>Records in this organization</small></article>
              <article className="metric-card"><span className="metric-label">YOUR ROLE</span><strong>{selectedOrganization?.role ?? "Member"}</strong><small>Organization access level</small></article>
              <article className="metric-card"><span className="metric-label">ORGANIZATION</span><strong className="metric-org">{selectedOrganization?.display_name ?? "—"}</strong><small>{selectedOrganization?.slug ?? ""}</small></article>
            </section>

            <section className="content-section" id="customers">
              <div className="section-heading"><div><div className="eyebrow">CUSTOMER RELATIONSHIPS</div><h2>Customers</h2></div><span className="section-note">{working ? "Updating…" : "Tenant-scoped records"}</span></div>
              <div className="customer-layout">
                <section className="panel customer-list" aria-labelledby="customer-list-title">
                  <div className="panel-heading"><div><h3 id="customer-list-title">Customer directory</h3><p>Customers belonging to the selected organization</p></div><span className="count-pill">{customers.length}</span></div>
                  {customers.length === 0 ? <div className="empty-state"><span aria-hidden="true">◎</span><strong>No customers yet</strong><p>Add your first customer to begin building your directory.</p></div> :
                    <div className="table-scroll"><table><thead><tr><th>Customer</th><th>Code</th><th>Email</th><th>Phone</th></tr></thead><tbody>{customers.map((customer) => <tr key={customer.id}><td><strong>{customer.name}</strong></td><td><span className="code-value">{customer.external_id}</span></td><td>{customer.email || "—"}</td><td>{customer.phone || "—"}</td></tr>)}</tbody></table></div>}
                </section>
                <section className="panel customer-form-panel">
                  <div className="panel-heading"><div><h3>Add customer</h3><p>Create a customer record</p></div></div>
                  <form className="customer-form" onSubmit={(event) => void createCustomer(event)}>
                    <label htmlFor="customer-code">Customer code</label><input id="customer-code" value={customerCode} onChange={(event) => setCustomerCode(event.target.value)} maxLength={200} required placeholder="CUS-0001" />
                    <label htmlFor="customer-name">Customer name</label><input id="customer-name" value={customerName} onChange={(event) => setCustomerName(event.target.value)} maxLength={200} required placeholder="Company or contact name" />
                    <label htmlFor="customer-email">Email <span>(optional)</span></label><input id="customer-email" type="email" value={customerEmail} onChange={(event) => setCustomerEmail(event.target.value)} maxLength={254} placeholder="accounts@example.com" />
                    <label htmlFor="customer-phone">Phone <span>(optional)</span></label><input id="customer-phone" value={customerPhone} onChange={(event) => setCustomerPhone(event.target.value)} maxLength={50} placeholder="+65 6000 0000" />
                    <button className="primary-button" type="submit" disabled={working}>{working ? "Saving…" : "Save customer"}</button>
                  </form>
                </section>
              </div>
            </section>
            <section className="content-section" id="organization">
              <div className="section-heading"><div><div className="eyebrow">ORGANIZATION</div><h2>Organization access</h2></div></div>
              <div className="panel organization-panel"><div><strong>{selectedOrganization?.display_name}</strong><p>You are signed in as {session.email || session.subject}. Your access is checked against this organization’s active membership on every customer request.</p></div><span className="role-pill">{selectedOrganization?.role}</span></div>
              <form className="new-org-form" onSubmit={(event) => void createOrganization(event)}>
                <label htmlFor="additional-org-name">Create another organization</label><div><input id="additional-org-name" value={organizationName} onChange={(event) => setOrganizationName(event.target.value)} maxLength={160} required placeholder="Organization name" /><button className="secondary-button" type="submit" disabled={working || !session.email_verified}>Create organization</button></div>
              </form>
            </section>
          </>
        )}
        <footer className="page-footer"><span>ARIMA · Precision Operations</span><span>Organization data is isolated by tenant and database policy.</span></footer>
      </main>
    </div>
  );
}

export default App;
