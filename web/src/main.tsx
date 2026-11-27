import {
  StrictMode,
  useCallback,
  useMemo,
  useRef,
  useEffect,
  useState,
  type FormEvent,
} from "react";
import { createRoot } from "react-dom/client";
import {
  APIError,
  api,
  post,
  setCSRF,
  useData,
  timestamp,
  type Me,
} from "./api";
import {
  Badge,
  ErrorBox,
  Icon,
  Loading,
  Modal,
  PageHeading,
} from "./components/UI";
import { Overview, type Dashboard } from "./overview/Overview";
import { Requests, RequestDetail } from "./requests/Requests";
import {
  Experiments,
  BatchModal,
  BatchStatus,
} from "./experiments/Experiments";
import { Reports, Grants } from "./reports/Reports";
import { Account } from "./components/Account";
import { Appearance } from "./components/Appearance";
import { DuckStory, type DuckFeedback } from "./components/DuckStory";
import "./theme.css";
import "./style.css";
const pages = [
  { id: "overview", label: "Overview" },
  { id: "requests", label: "Requests" },
  { id: "experiments", label: "Experiments" },
  { id: "reports", label: "Weekly reports" },
  { id: "grants", label: "Resources" },
];
const titles: Record<string, string> = {
  overview: "Workspace overview",
  requests: "Request activity",
  experiments: "Experiments",
  reports: "Weekly reports",
  grants: "Resources",
};
function Brand() {
  return (
    <a className="brand" href="#overview" aria-label="SoCPool">
      <span className="brand-mark" aria-hidden>
        <i />
        <i />
        <i />
        <i />
      </span>
      <span>SoCPool</span>
    </a>
  );
}
function measurementWindow(hours: string) {
  const now = Date.now();
  return new URLSearchParams({
    from: new Date(now - Number(hours) * 3600000).toISOString(),
    to: new Date(now).toISOString(),
  }).toString();
}
function App() {
  const [account, setAccount] = useState(false);
  const [me, setMe] = useState<Me>();
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(location.hash.slice(1) || "overview");
  const [revision, setRevision] = useState(0);
  const [hours, setHours] = useState("1");
  const [batch, setBatch] = useState(false);
  const [batches, setBatches] = useState(false);
  const [request, setRequest] = useState("");
  const [connected, setConnected] = useState(false);
  const [manual, setManual] = useState(0);
  const query = useMemo(
    () => measurementWindow(hours),
    [hours, manual, page, me],
  );
  useEffect(() => {
    api<Me>("/api/v1/me")
      .then((v) => {
        setMe(v);
        setCSRF(v.csrf);
      })
      .catch(() => {})
      .finally(() => setLoading(false));
    const expire = () => setMe(undefined);
    window.addEventListener("session-expired", expire);
    return () => window.removeEventListener("session-expired", expire);
  }, []);
  useEffect(() => {
    const change = () => setPage(location.hash.slice(1) || "overview");
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    if (!me) return;
    let events: EventSource;
    let lastUpdate = 0;
    let lastContact = Date.now();
    const refresh = () => {
      if (document.hidden || Date.now() - lastUpdate < 1000) return;
      lastUpdate = Date.now();
      setRevision((v) => v + 1);
    };
    const heartbeat = () => {
      lastContact = Date.now();
      setConnected(true);
    };
    const connect = () => {
      events?.close();
      lastContact = Date.now();
      events = new EventSource("/api/v1/events");
      events.onopen = heartbeat;
      events.onerror = () => setConnected(false);
      events.addEventListener("heartbeat", heartbeat);
      events.addEventListener("change", () => {
        heartbeat();
        refresh();
      });
      events.addEventListener("snapshot", heartbeat);
    };
    const resume = () => {
      if (document.hidden) return;
      if (
        Date.now() - lastContact > 10000 ||
        events.readyState !== EventSource.OPEN
      )
        connect();
      refresh();
    };
    const online = () => {
      connect();
      refresh();
    };
    connect();
    const watch = window.setInterval(() => {
      if (!document.hidden && Date.now() - lastContact > 15000) {
        setConnected(false);
        resume();
      }
    }, 15000);
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("online", online);
    return () => {
      window.clearInterval(watch);
      window.removeEventListener("online", online);
      document.removeEventListener("visibilitychange", resume);
      events.close();
    };
  }, [me]);
  const navigate = (id: string) => {
    location.hash = id;
    setPage(id);
  };
  const refresh = () => setManual((v) => v + 1);
  if (loading)
    return (
      <div className="boot">
        <Loading />
      </div>
    );
  if (!me)
    return (
      <Login
        onLogin={(v) => {
          setMe(v);
          setCSRF(v.csrf);
        }}
      />
    );
  const current = titles[page] || titles.overview;
  return (
    <div className="app-shell">
      <a
        className="skip-link"
        href="#main-content"
        onClick={(event) => {
          event.preventDefault();
          document.getElementById("main-content")?.focus();
        }}
      >
        Skip to content
      </a>
      <aside className="sidebar">
        <Brand />
        <nav>
          {pages.map((item) => (
            <a
              key={item.id}
              href={"#" + item.id}
              className={page === item.id ? "nav-item active" : "nav-item"}
              aria-current={page === item.id ? "page" : undefined}
            >
              <Icon name={item.id} />
              {item.label}
              {page === item.id && <span className="nav-active-mark" />}
            </a>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <button className="sidebar-link" onClick={() => setBatches(true)}>
            <Icon name="requests" size={16} /> My batches
          </button>
          <button className="sidebar-link" onClick={() => setAccount(true)}>
            <Icon name="grants" size={16} /> API tokens
          </button>
          <div className="account">
            <span className="avatar">{me.principal.name.slice(-1)}</span>
            <div>
              <strong>{me.principal.name}</strong>
            </div>
            <button
              className="icon-button"
              aria-label="Sign out"
              onClick={async () => {
                await api("/auth/logout", { method: "POST" });
                setMe(undefined);
              }}
            >
              <Icon name="logout" size={16} />
            </button>
          </div>
        </div>
      </aside>
      <main className="main" id="main-content" tabIndex={-1}>
        <header className="topbar">
          <div className="breadcrumb">
            Workspace <span>/</span>{" "}
            {pages.find((p) => p.id === page)?.label || "Overview"}
          </div>
          <div className="topbar-meta">
            <Appearance />
            <span
              className={connected ? "live-indicator" : "offline-indicator"}
            >
              {connected ? "Live updates" : "Reconnecting"}
            </span>
            <span className="environment">{me.profile.toUpperCase()}</span>
          </div>
        </header>
        <div className="content">
          <PageHeading
            title={current}
            actions={
              <button className="button" onClick={() => setBatch(true)}>
                <Icon name="plus" size={17} />
                Submit batch
              </button>
            }
          />
          {(page === "overview" || page === "requests") && (
            <div className="window-bar">
              <div className="window-filter">
                <Icon name="clock" size={15} />
                <select
                  aria-label="Measurement window"
                  value={hours}
                  onChange={(e) => setHours(e.target.value)}
                >
                  <option value="1">Past hour</option>
                  <option value="6">Past 6 hours</option>
                  <option value="24">Past 24 hours</option>
                  <option value="168">Past 7 days</option>
                </select>
                <span className="window-divider" />
                <span>Asia/Singapore</span>
              </div>
              <button className="text-button" onClick={refresh}>
                <Icon name="refresh" size={14} />
                Refresh window
              </button>
            </div>
          )}
          {page === "overview" || !titles[page] ? (
            <OverviewLoader
              revision={revision}
              hours={hours}
              manual={manual}
              onRequest={setRequest}
              onNavigate={navigate}
            />
          ) : page === "requests" ? (
            <Requests
              revision={revision}
              windowQuery={query}
              onSelect={setRequest}
            />
          ) : page === "experiments" ? (
            <Experiments revision={revision} />
          ) : page === "reports" ? (
            <Reports
              admin={me.principal.role === "admin"}
              revision={revision}
            />
          ) : (
            <Grants admin={me.principal.role === "admin"} revision={revision} />
          )}
        </div>
      </main>
      {batch && (
        <BatchModal
          onClose={() => {
            setBatch(false);
            setRevision((x) => x + 1);
          }}
        />
      )}
      {request && <RequestDetail id={request} onClose={() => setRequest("")} />}{" "}
      {account && <Account onClose={() => setAccount(false)} />}{" "}
      {batches && <BatchList onClose={() => setBatches(false)} />}
    </div>
  );
}
function OverviewLoader({
  hours,
  manual,
  revision,
  onRequest,
  onNavigate,
}: {
  hours: string;
  manual: number;
  revision: number;
  onRequest: (id: string) => void;
  onNavigate: (page: string) => void;
}) {
  const dashboard = useCallback(
    () => "/api/v1/dashboard?" + measurementWindow(hours),
    [hours],
  );
  const { data, error, loading } = useData<Dashboard>(
    dashboard,
    revision,
    Number(hours) > 1 ? 30000 : 5000,
    manual,
  );
  return (
    <>
      <ErrorBox message={error} />
      {loading && !data ? (
        <Loading />
      ) : data ? (
        <Overview data={data} onRequest={onRequest} onNavigate={onNavigate} />
      ) : null}
    </>
  );
}
function Login({ onLogin }: { onLogin: (me: Me) => void }) {
  const ducks = useRef<DuckFeedback>(null);
  const { data: options } = useData<{ soclaas_key: boolean }>("/auth/options");
  const [privateEntry, setPrivateEntry] = useState(false);
  const isCredential = (element: EventTarget | null) =>
    element instanceof HTMLInputElement && element.type === "password";

  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const fields = new FormData(form);
    setError("");
    setBusy(true);
    try {
      const result = await post<Me | { redirect: string }>("/auth/login", {
        token: String(fields.get("token")).trim(),
        password: fields.get("password"),
      });
      form.reset();
      if ("redirect" in result) {
        window.location.assign(result.redirect);
        return;
      }
      await ducks.current?.react("success");
      onLogin(result);
    } catch (e) {
      if (e instanceof APIError && e.code === "invalid_credentials")
        void ducks.current?.react("rejected");
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <main className="login-layout">
      <DuckStory ref={ducks} privateEntry={privateEntry || busy} />
      <form
        className="login-form"
        onFocus={(event) => setPrivateEntry(isCredential(event.target))}
        onBlur={(event) => setPrivateEntry(isCredential(event.relatedTarget))}
        onSubmit={submit}
        aria-label="Sign in"
      >
        <Brand />
        <label>
          {options?.soclaas_key
            ? "SoCLaaS API key or SoCPool token"
            : "Original token"}
          <input
            type="password"
            readOnly={busy}
            name="token"
            autoComplete="off"
            required
            spellCheck={false}
            autoCapitalize="none"
          />
        </label>
        <label>
          Shared password
          <input
            type="password"
            readOnly={busy}
            name="password"
            autoComplete="current-password"
            required
          />
        </label>
        <ErrorBox message={error} />
        <button className="button full-width" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </button>
      </form>
    </main>
  );
}
function BatchList({ onClose }: { onClose: () => void }) {
  const { data, error } = useData<{
    data: { id: string; status: string; total: number; created_at: string }[];
  }>("/api/v1/batches");
  const [id, setId] = useState("");
  return (
    <Modal title="My batches" onClose={onClose}>
      <ErrorBox message={error} />
      {id ? (
        <>
          <button className="text-button" onClick={() => setId("")}>
            Back to batches
          </button>
          <BatchStatus id={id} />
        </>
      ) : data?.data.length ? (
        <div className="batch-list">
          {data.data.map((b) => (
            <button key={b.id} onClick={() => setId(b.id)}>
              <span className="mono">{b.id.slice(0, 8)}</span>
              <Badge value={b.status} />
              <span>{b.total} items</span>
              <small>{timestamp(b.created_at)}</small>
              <Icon name="arrow" size={14} />
            </button>
          ))}
        </div>
      ) : (
        <p className="muted">No batches yet</p>
      )}
    </Modal>
  );
}
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
