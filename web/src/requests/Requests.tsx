import { useState } from "react";
import {
  api,
  duration,
  short,
  timestamp,
  useData,
  type Attempt,
  type RequestRecord,
} from "../api";
import { Badge, Empty, ErrorBox, Icon, Loading, Modal } from "../components/UI";
export function RequestTable({
  requests,
  onSelect,
}: {
  requests: RequestRecord[];
  onSelect: (id: string) => void;
}) {
  if (!requests.length) return <Empty title="No requests" />;
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Request / task</th>
            <th>Model</th>
            <th>Outcome</th>
            <th className="numeric">Attempts</th>
            <th className="numeric">Queue</th>
            <th className="numeric">Upstream</th>
            <th>Accepted (SGT)</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {requests.map((r) => (
            <tr key={r.request_id}>
              <td>
                <button
                  className="row-link mono"
                  onClick={() => onSelect(r.request_id)}
                >
                  {short(r.request_id)}
                </button>
                {r.task_id && <small className="cell-sub">{r.task_id}</small>}
              </td>
              <td>
                {r.model}
                <small className="cell-sub">{r.mode}</small>
              </td>
              <td>
                <Badge value={r.status} />
                {r.error_code && <small className="cell-sub">{r.error_code}</small>}
              </td>
              <td className="numeric mono">{r.attempt_count}</td>
              <td className="numeric mono">
                {duration(r.timing.queue_time_ms)}
              </td>
              <td className="numeric mono">
                {duration(r.timing.upstream_latency_ms)}
              </td>
              <td className="muted small">{timestamp(r.accepted_at)}</td>
              <td>
                <button
                  className="icon-button"
                  onClick={() => onSelect(r.request_id)}
                  aria-label={`Open request ${r.request_id}`}
                >
                  <Icon name="arrow" size={16} />
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
export function Requests({
  revision,
  onSelect,
  windowQuery,
}: {
  revision: number;
  onSelect: (id: string) => void;
  windowQuery: string;
}) {
  const [status, setStatus] = useState("");
  const [model, setModel] = useState("");
  const [cursor, setCursor] = useState("");
  const path = `/api/v1/requests?${windowQuery}&limit=100&state=${status}&model=${encodeURIComponent(model)}${cursor ? "&cursor=" + encodeURIComponent(cursor) : ""}`;
  const { data, error, loading } = useData<{
    data: RequestRecord[];
    next_cursor: string;
  }>(path, revision);
  return (
    <>
      <div className="toolbar">
        <label>
          Outcome
          <select
            value={status}
            onChange={(e) => {
              setStatus(e.target.value);
              setCursor("");
            }}
          >
            <option value="">All outcomes</option>
            {[
              "succeeded",
              "failed",
              "partial",
              "unknown",
              "queued",
              "sending",
              "cancelled",
              "expired",
            ].map((x) => (
              <option key={x}>{x}</option>
            ))}
          </select>
        </label>
        <label>
          Model
          <input
            placeholder="All models"
            value={model}
            onChange={(e) => {
              setModel(e.target.value);
              setCursor("");
            }}
          />
        </label>
      </div>
      <ErrorBox message={error} />
      <section className="panel">
        {loading && !data ? (
          <Loading />
        ) : (
          <RequestTable requests={data?.data || []} onSelect={onSelect} />
        )}
      </section>
      <div className="pagination">
        <button
          className="button secondary"
          disabled={!cursor}
          onClick={() => setCursor("")}
        >
          First page
        </button>

        <button
          className="button secondary"
          disabled={!data?.next_cursor}
          onClick={() => setCursor(data!.next_cursor)}
        >
          Next page <Icon name="arrow" size={14} />
        </button>
      </div>
    </>
  );
}
export function RequestDetail({
  id,
  onClose,
}: {
  id: string;
  onClose: () => void;
}) {
  const [revision, setRevision] = useState(0);
  const { data, error } = useData<RequestRecord>(
    `/api/v1/requests/${id}`,
    revision,
  );
  const attempts = useData<{ data: Attempt[] }>(
    `/api/v1/requests/${id}/attempts`,
    revision,
  );
  const [actionError, setActionError] = useState("");
  const r = data;
  const cancel = async () => {
    try {
      await api(`/api/v1/requests/${id}/cancel`, { method: "POST" });
      setRevision((x) => x + 1);
    } catch (e) {
      setActionError((e as Error).message);
    }
  };
  return (
    <Modal title="Request trace" onClose={onClose}>
      <ErrorBox message={error || actionError} />
      {!r ? (
        <Loading />
      ) : (
        <>
          <div className="detail-id">
            <code>{id}</code>
            <button
              className="text-button"
              onClick={() => navigator.clipboard.writeText(id)}
            >
              Copy ID
            </button>
          </div>
          <div className="detail-summary">
            <Badge value={r.status} />
            <span>{r.model}</span>
            <span>{r.mode}</span>
            <span>{timestamp(r.accepted_at)} SGT</span>
          </div>
          {r.error_code && (
            <div className="error">{r.error_code.replaceAll("_", " ")}</div>
          )}
          <div className="timing-grid">
            {[
              ["Queue", r.timing.queue_time_ms],
              ["Retry wait", r.timing.retry_wait_ms],
              ["Upstream total", r.timing.upstream_total_ms],
              ["First output", r.timing.first_output_ms],
              ["Gateway remainder", r.timing.gateway_exclusive_ms],
              ["End to end", r.timing.end_to_end_ms],
            ].map(([label, value]) => (
              <div key={String(label)}>
                <span>{label}</span>
                <strong>{duration(value as number | null)}</strong>
              </div>
            ))}
          </div>
          <div className="outcome-row">
            <span>
              Upstream <strong>{r.upstream_outcome || "Pending"}</strong>
            </span>
            <span>
              Delivery <strong>{r.delivery_outcome || "Pending"}</strong>
            </span>
            <span>
              Measurement <strong>{r.measurement_quality}</strong>
            </span>
          </div>
          <h3>Attempt ledger</h3>
          <div className="attempt-list">
            {attempts.data?.data.length ? (
              attempts.data.data.map((a) => (
                <article key={a.attempt_id} className="attempt">
                  <div className="attempt-number">{a.ordinal}</div>
                  <div>
                    <div>
                      <Badge value={a.state} />
                      <span className="mono small">{a.grant_alias}</span>
                    </div>
                    <p>
                      {a.start_at
                        ? timestamp(a.start_at)
                        : "Start not observed"}{" "}
                      · HTTP {a.upstream_status || "—"}
                      {a.upstream_code != null && ` · ${a.upstream_code}`} ·{" "}
                      {duration(a.duration_ms)}
                    </p>
                    <small>
                      TTFB {duration(a.ttfb_ms)} · First semantic output{" "}
                      {duration(a.first_output_ms)}
                      {a.failure_phase && " · " + a.failure_phase}
                      {a.retry_after && " · Retry-After: " + a.retry_after}
                    </small>
                  </div>
                </article>
              ))
            ) : (
              <p className="muted">No upstream attempt has started.</p>
            )}
          </div>
          <div className="modal-actions">
            <button
              className="button secondary"
              onClick={() => setRevision((x) => x + 1)}
            >
              <Icon name="refresh" size={16} />
              Refresh
            </button>
            {["queued", "retry_wait", "sending", "leased"].includes(
              r.status,
            ) && (
              <button className="button danger" onClick={cancel}>
                Cancel this request
              </button>
            )}
          </div>
        </>
      )}
    </Modal>
  );
}
