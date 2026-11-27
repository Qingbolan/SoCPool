import { QuotaEditor } from "../components/QuotaEditor";
import { useState } from "react";
import {
  api,
  post,
  useData,
  number,
  timestamp,
  type Grant,
  type Stats,
} from "../api";
import { Badge, Empty, ErrorBox, Icon, Loading, Modal } from "../components/UI";
type Report = {
  id: string;
  week_start: string;
  week_end: string;
  version: number;
  as_of: string;
  delivery_status: string;
  report: {
    scope: string;
    stats: Stats;
    contribution: {
      consumption: number;
      contribution: number;
      borrowed: number;
      lent: number;
    };
  };
};
export function Reports({
  admin,
  revision,
}: {
  admin: boolean;
  revision: number;
}) {
  const { data, error, loading, reload } = useData<{ data: Report[] }>(
    "/api/v1/reports",
    revision,
  );
  const [selected, setSelected] = useState<Report>();
  const [actionError, setActionError] = useState("");
  const generate = async () => {
    try {
      await post("/api/v1/reports/generate", {});
      reload();
    } catch (e) {
      setActionError((e as Error).message);
    }
  };
  return (
    <>
      <div className="report-intro">
        <span>{admin ? "Pool" : "Personal"} · Mondays 09:00 SGT</span>
        {admin && (
          <button className="button secondary" onClick={generate}>
            Generate previous week
          </button>
        )}
      </div>
      <ErrorBox message={error || actionError} />
      <section className="panel">
        {loading && !data ? (
          <Loading />
        ) : data?.data.length ? (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Reporting week (SGT)</th>
                  <th>Version</th>
                  <th>Consumption</th>
                  <th>Contribution</th>
                  <th>Delivery</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {data.data.map((r) => (
                  <tr key={r.id}>
                    <td>
                      {timestamp(r.week_start).split(",")[0]} —{" "}
                      {timestamp(r.week_end).split(",")[0]}
                    </td>
                    <td className="mono">v{r.version}</td>
                    <td className="numeric mono">
                      {number(r.report.contribution.consumption)}
                    </td>
                    <td className="numeric mono">
                      {number(r.report.contribution.contribution)}
                    </td>
                    <td>
                      <Badge value={r.delivery_status} />
                    </td>
                    <td>
                      <button
                        className="text-button"
                        onClick={() => setSelected(r)}
                      >
                        Read report <Icon name="arrow" size={14} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty title="No reports yet" />
        )}
      </section>
      {selected && (
        <Modal
          title="Weekly usage report"
          onClose={() => setSelected(undefined)}
        >
          <p className="muted">
            Frozen at {timestamp(selected.as_of)} SGT · Version{" "}
            {selected.version}
          </p>
          <div className="timing-grid">
            {[
              ["Logical calls", selected.report.stats.counts.logical_calls],
              ["Attempts consumed", selected.report.contribution.consumption],
              [
                "Attempts contributed",
                selected.report.contribution.contribution,
              ],
              ["Borrowed", selected.report.contribution.borrowed],
              ["Lent", selected.report.contribution.lent],
              ["Unknown", selected.report.stats.counts.unknown],
            ].map(([k, v]) => (
              <div key={k}>
                <span>{k}</span>
                <strong>{number(v as number)}</strong>
              </div>
            ))}
          </div>
          <details>
            <summary>Frozen report data</summary>
            <pre>{JSON.stringify(selected.report, null, 2)}</pre>
          </details>
        </Modal>
      )}
    </>
  );
}
export function Grants({
  admin,
  revision,
}: {
  admin: boolean;
  revision: number;
}) {
  const { data, error, reload } = useData<{ data: Grant[] }>(
    "/api/v1/grants",
    revision,
  );
  const [selected, setSelected] = useState<Grant>();
  const [edit, setEdit] = useState(false);
  const [editing, setEditing] = useState<Grant>();
  const [actionError, setActionError] = useState("");
  const toggle = async (g: Grant) => {
    try {
      await api(`/api/v1/grants/${g.id}`, {
        method: "PATCH",
        headers: { "If-Match": String(g.version) },
        body: JSON.stringify({
          status: g.status === "active" ? "paused" : "active",
          reason: g.status === "active" ? "Paused by administrator" : "",
        }),
      });
      setSelected(undefined);
      reload();
    } catch (e) {
      setActionError((e as Error).message);
    }
  };
  return (
    <>
      {admin && (
        <div className="toolbar">
          <button
            className="button secondary"
            onClick={() => {
              setEditing(undefined);
              setEdit(true);
            }}
          >
            Register grant
          </button>
        </div>
      )}
      <ErrorBox message={error || actionError} />
      <div className="resource-grid">
        {data?.data.map((g) => (
          <section className="panel resource" key={g.id}>
            <div className="resource-top">
              <div className="resource-symbol">
                <Icon name="grants" size={22} />
              </div>
              <Badge value={g.status} />
            </div>
            <h2>{g.alias}</h2>
            <p className="mono small muted">{g.id}</p>
            <dl className="definition">
              <div>
                <dt>Models</dt>
                <dd>{Object.keys(g.models).join(", ")}</dd>
              </div>
              <div>
                <dt>Resource share</dt>
                <dd>{g.share} starts / s</dd>
              </div>
              <div>
                <dt>Access</dt>
                <dd>{g.shared ? "Shared" : "Exclusive"}</dd>
              </div>
              <div>
                <dt>Valid until</dt>
                <dd>{new Date(g.expires_at).toLocaleDateString("en-SG")}</dd>
              </div>
              {admin && (
                <div>
                  <dt>Policy version</dt>
                  <dd className="mono">{g.version}</dd>
                </div>
              )}
            </dl>
            {admin && (
              <button
                className="text-button"
                onClick={() => {
                  setEditing(g);
                  setEdit(true);
                }}
              >
                Edit authorization
              </button>
            )}
            {g.reason && <p className="resource-reason">{g.reason}</p>}
            {admin && (
              <button
                className="button secondary full-width"
                onClick={() => setSelected(g)}
              >
                {g.status === "active" ? "Pause resource" : "Resume resource"}
              </button>
            )}
          </section>
        ))}
      </div>
      {admin && <DomainStatus revision={revision} />}
      {selected && (
        <Modal
          title={
            selected.status === "active"
              ? "Pause this resource?"
              : "Resume this resource?"
          }
          onClose={() => setSelected(undefined)}
        >
          <p>
            <strong>{selected.alias}</strong> · version {selected.version}
          </p>
          <p>
            Applies to {selected.members.join(", ")}.{" "}
            {selected.status === "active"
              ? "New dispatches will stop. In-flight calls will be cancelled where possible."
              : "Only requests covered by the current authorization will be eligible."}
          </p>
          <p className="small muted">Domains: {selected.domains.join(", ")}</p>
          <div className="modal-actions">
            <button
              className="button secondary"
              onClick={() => setSelected(undefined)}
            >
              Keep current state
            </button>
            <button className="button" onClick={() => toggle(selected)}>
              Confirm {selected.status === "active" ? "pause" : "resume"}
            </button>
          </div>
        </Modal>
      )}
      {edit && (
        <GrantEditor
          existing={editing}
          onClose={() => setEdit(false)}
          onSaved={() => {
            setEdit(false);
            reload();
          }}
        />
      )}
    </>
  );
}
function DomainStatus({ revision }: { revision: number }) {
  const [editDomain, setEditDomain] = useState("");
  const { data, reload } = useData<{
    quota_domains: {
      id: string;
      starts_per_second: number;
      inflight: number;
      max_inflight: number;
      frozen: boolean;
      reason: string;
      cooldown_until: string;
    }[];
  }>("/api/v1/pool/status", revision);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState("");
  const resume = async () => {
    try {
      await post(
        `/api/v1/quota-domains/${encodeURIComponent(selected)}/resume`,
        {},
      );
      setSelected("");
      reload();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  return (
    <section className="panel">
      <div className="panel-heading">
        <div>
          <h2>Quota domains</h2>
        </div>
      </div>
      <ErrorBox message={error} />
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Domain</th>
              <th>Rate / s</th>
              <th>In flight</th>
              <th>State</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {data?.quota_domains.map((d) => (
              <tr key={d.id}>
                <td className="mono small">{d.id}</td>
                <td>{d.starts_per_second}</td>
                <td>
                  {d.inflight} / {d.max_inflight}
                </td>
                <td>
                  {d.frozen ? (
                    <Badge value="paused" />
                  ) : new Date(d.cooldown_until) > new Date() ? (
                    <Badge value="retry_wait" />
                  ) : (
                    <Badge value="active" />
                  )}
                  {d.reason && <small className="cell-sub">{d.reason}</small>}
                </td>
                <td>
                  {!d.id.startsWith("benchmark:") && (
                    <button
                      className="text-button"
                      onClick={() => setEditDomain(d.id)}
                    >
                      Edit limits
                    </button>
                  )}
                  {d.frozen && (
                    <button
                      className="text-button"
                      onClick={() => setSelected(d.id)}
                    >
                      Resume after verification
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editDomain && (
        <QuotaEditor
          id={editDomain}
          onClose={() => setEditDomain("")}
          onSaved={() => {
            setEditDomain("");
            reload();
          }}
        />
      )}
      {selected && (
        <Modal
          title="Resume verified quota domain"
          onClose={() => setSelected("")}
        >
          <p>
            Confirm that <strong>{selected}</strong> has available authorized
            capacity and that the upstream restriction has been resolved.
          </p>
          <div className="modal-actions">
            <button className="button" onClick={resume}>
              Resume this domain
            </button>
          </div>
        </Modal>
      )}
    </section>
  );
}
function GrantEditor({
  existing,
  onClose,
  onSaved,
}: {
  onClose: () => void;
  onSaved: () => void;
  existing?: Grant;
}) {
  const [value, setValue] = useState(
    JSON.stringify(
      existing
        ? { ...existing, secret_ref: "" }
        : {
            id: "",
            alias: "",
            owner_id: "a",
            project_id: "mock-project",
            members: ["a"],
            domains: ["mock-project"],
            models: { "mock-chat": ["/v1/chat/completions"] },
            secret_ref: "dev/mock-a",
            base_url: "http://127.0.0.1:8091",
            status: "paused",
            expires_at: "2027-12-31T00:00:00Z",
            authorization_ref: "",
            shared: false,
            share: 1,
          },
      null,
      2,
    ),
  );
  const [error, setError] = useState("");
  const save = async () => {
    try {
      const record = JSON.parse(value);
      if (existing) {
        delete record.id;
        if (!record.secret_ref) delete record.secret_ref;
        await api("/api/v1/grants/" + encodeURIComponent(existing.id), {
          method: "PATCH",
          headers: { "If-Match": String(existing.version) },
          body: JSON.stringify(record),
        });
      } else {
        await post("/api/v1/grants", record);
      }
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  return (
    <Modal
      title={
        existing ? "Edit authorized resource" : "Register authorized resource"
      }
      onClose={onClose}
    >
      <ErrorBox message={error} />
      <label>
        Authorization (JSON, secret references only)
        <textarea
          className="code-editor"
          rows={18}
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
      </label>
      <div className="modal-actions">
        <button className="button" onClick={save}>
          {existing ? "Confirm authorization change" : "Register grant"}
        </button>
      </div>
    </Modal>
  );
}
