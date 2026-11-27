import { RequestTable, RequestDetail } from "../requests/Requests";
import type { RequestRecord } from "../api";
import { useState, type FormEvent } from "react";
import {
  api,
  post,
  useData,
  download,
  duration,
  number,
  short,
  timestamp,
  type Experiment,
  type Run,
  type Stats,
} from "../api";
import {
  Badge,
  Empty,
  ErrorBox,
  Icon,
  Loading,
  Modal,
  Stat,
} from "../components/UI";
const manifestTemplate = {
  program_commit: "",
  dataset_hash: "",
  model: "mock-chat",
  prompt_template_hash: "",
  seed: 42,
  timeout_ms: 90000,
  warmup_seconds: 30,
  measurement_seconds: 300,
  methods: {
    baseline: { starts_per_second: 4, max_inflight: 16 },
    candidate: { starts_per_second: 4, max_inflight: 16 },
  },
};
export function Experiments({ revision }: { revision: number }) {
  const [selected, setSelected] = useState("");
  const [newExperiment, setNewExperiment] = useState(false);
  const [newRun, setNewRun] = useState(false);
  const [left, setLeft] = useState("");
  const [right, setRight] = useState("");
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState(false);
  const experiments = useData<{ data: Experiment[] }>(
    "/api/v1/experiments",
    revision,
  );
  const chosen = selected || experiments.data?.data[0]?.id;
  const runs = useData<{ data: Run[] }>(
    chosen ? `/api/v1/experiments/${chosen}/runs` : "/api/v1/experiments",
    revision,
  );
  const doExport = async () => {
    setExporting(true);
    try {
      await download(
        `/api/v1/experiments/${chosen}/export`,
        "socpool-experiment.jsonl",
      );
      setError("");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setExporting(false);
    }
  };
  return (
    <>
      <div className="toolbar">
        <label>
          Experiment
          <select
            value={chosen || ""}
            onChange={(e) => {
              setSelected(e.target.value);
              setLeft("");
              setRight("");
            }}
          >
            {experiments.data?.data.map((e) => (
              <option key={e.id} value={e.id}>
                {e.name}
              </option>
            ))}
          </select>
        </label>
        <div className="toolbar-end">
          <button
            className="button secondary"
            onClick={() => setNewExperiment(true)}
          >
            <Icon name="plus" size={16} />
            New experiment
          </button>
          {chosen && (
            <>
              <button
                className="button secondary"
                disabled={exporting}
                onClick={doExport}
              >
                <Icon name="download" size={16} />
                {exporting ? "Preparing…" : "Export ledger"}
              </button>
              <button className="button" onClick={() => setNewRun(true)}>
                Create run
              </button>
            </>
          )}
        </div>
      </div>
      <ErrorBox message={error || experiments.error} />
      {experiments.loading && !experiments.data ? (
        <Loading />
      ) : !chosen ? (
        <Empty title="No experiments yet" />
      ) : (
        <>
          <section className="panel">
            <div className="panel-heading">
              <div>
                <h2>Run ledger</h2>
              </div>
              <span className="mono small muted">{short(chosen)}</span>
            </div>
            {runs.data?.data.length ? (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Run</th>
                      <th>Mode</th>
                      <th>Status</th>
                      <th>Client wall time</th>
                      <th>Created (SGT)</th>
                      <th>Compare</th>
                    </tr>
                  </thead>
                  <tbody>
                    {runs.data.data.map((run) => (
                      <tr key={run.id}>
                        <td className="mono">{short(run.id)}</td>
                        <td>{run.mode}</td>
                        <td>
                          <Badge value={run.status} />
                        </td>
                        <td>{duration(run.client_wall_ms)}</td>
                        <td className="small muted">
                          {timestamp(run.created_at)}
                        </td>
                        <td>
                          <div className="segmented">
                            <button
                              className={left === run.id ? "selected" : ""}
                              onClick={() => setLeft(run.id)}
                            >
                              A
                            </button>
                            <button
                              className={right === run.id ? "selected" : ""}
                              onClick={() => setRight(run.id)}
                            >
                              B
                            </button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <Empty title="No runs yet" />
            )}
          </section>
          {(left || right) && (
            <div className="compare-grid">
              {[left, right].map((id, i) => (
                <section className="panel compare" key={i}>
                  <div className="compare-label">
                    {i === 0 ? "A" : "B"}{" "}
                    <span>{id ? short(id) : "Select a run"}</span>
                  </div>
                  {id ? (
                    <RunStats id={id} />
                  ) : (
                    <Empty title={`Select run ${i === 0 ? "A" : "B"}`} />
                  )}
                </section>
              ))}
            </div>
          )}
          {left && right && (
            <ManifestDiff
              left={runs.data?.data.find((r) => r.id === left)}
              right={runs.data?.data.find((r) => r.id === right)}
            />
          )}
          <details className="integration-note">
            <summary>Request headers</summary>
            <pre>{`X-Experiment-ID: ${chosen}\nX-Run-ID: ${left || runs.data?.data[0]?.id || "<run-id>"}\nX-Task-ID: q028\nX-Method-ID: baseline`}</pre>
          </details>
        </>
      )}
      {newExperiment && (
        <NewExperiment
          onClose={() => setNewExperiment(false)}
          onCreated={(id) => {
            setSelected(id);
            experiments.reload();
            setNewExperiment(false);
          }}
        />
      )}
      {newRun && chosen && (
        <NewRun
          experiment={chosen}
          onClose={() => setNewRun(false)}
          onCreated={() => {
            runs.reload();
            setNewRun(false);
          }}
        />
      )}
    </>
  );
}
function RunStats({ id }: { id: string }) {
  const [metric, setMetric] = useState("upstream_latency_ms");
  const metricNames: Record<string, string> = {
    upstream_latency_ms: "Upstream",
    queue_time_ms: "Queue",
    end_to_end_ms: "End to end",
    first_output_ms: "First output",
  };
  const { data, error, loading } = useData<Stats>(
    `/api/v1/runs/${id}/stats?latency=${metric}`,
  );
  const run = useData<Run>(`/api/v1/runs/${id}`);
  const [finish, setFinish] = useState(false);
  return (
    <>
      <label>
        Latency population
        <select
          aria-label="Run latency metric"
          value={metric}
          onChange={(e) => setMetric(e.target.value)}
        >
          {Object.entries(metricNames).map(([key, name]) => (
            <option key={key} value={key}>
              {name} · successful calls
            </option>
          ))}
        </select>
      </label>
      <ErrorBox message={error} />
      {loading ? (
        <Loading />
      ) : (
        data && (
          <>
            <div className="compare-stats">
              <Stat
                label="Logical calls"
                value={number(data.counts.logical_calls)}
                note={`${data.counts.succeeded} successful · ${data.counts.pending} pending`}
              />
              <Stat
                label="Client wall time"
                value={duration(data.client_wall_ms)}
              />
              <Stat
                label={metricNames[metric] + " p95"}
                value={duration(data.latency.p95)}
                note={`${data.latency.observed} observed / ${data.latency.missing} missing`}
              />
              <Stat
                label="Cumulative API time"
                value={duration(data.parallelism.cumulative_api_ms)}
                note={`${data.parallelism.duration_missing_count} intervals missing`}
              />
            </div>
            <dl className="definition">
              <div>
                <dt>API active time</dt>
                <dd>{duration(data.parallelism.api_active_ms)}</dd>
              </div>
              <div>
                <dt>Effective parallelism</dt>
                <dd>{number(data.parallelism.effective_parallelism)}</dd>
              </div>
              <div>
                <dt>Input / output tokens</dt>
                <dd>
                  {number(data.usage.input_tokens)} /{" "}
                  {number(data.usage.output_tokens)}
                </dd>
              </div>
              <div>
                <dt>Token observations</dt>
                <dd>
                  {data.usage.input_observed} / {data.usage.attempt_denominator}{" "}
                  attempts
                </dd>
              </div>
            </dl>

            {run.data?.status === "running" && (
              <button
                className="button secondary"
                onClick={() => setFinish(true)}
              >
                Record client result
              </button>
            )}
          </>
        )
      )}
      {run.data && <RunLedger run={run.data} />}
      {finish && <FinishRun id={id} onClose={() => setFinish(false)} />}
    </>
  );
}
function ManifestDiff({ left, right }: { left?: Run; right?: Run }) {
  if (!left || !right) return null;
  const keys = [
    ...new Set([...Object.keys(left.manifest), ...Object.keys(right.manifest)]),
  ];
  return (
    <section className="panel">
      <div className="panel-heading">
        <div>
          <h2>Configuration comparison</h2>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Manifest field</th>
              <th>Run A</th>
              <th>Run B</th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => {
              const a = JSON.stringify(left.manifest[k]) ?? "Not recorded";
              const b = JSON.stringify(right.manifest[k]) ?? "Not recorded";
              return (
                <tr key={k} className={a !== b ? "different" : ""}>
                  <td>{k}</td>
                  <td className="mono small wrap">{a}</td>
                  <td className="mono small wrap">{b}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}
function NewExperiment({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (id: string) => void;
}) {
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const out = await post<Experiment>("/api/v1/experiments", { name });
      onCreated(out.id);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title="New experiment" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBox message={error} />
        <label>
          Experiment name
          <input
            autoFocus
            required
            maxLength={200}
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Retrieval quality · December evaluation"
          />
        </label>
        <div className="modal-actions">
          <button className="button" disabled={busy}>
            {busy ? "Creating…" : "Create experiment"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
function NewRun({
  experiment,
  onClose,
  onCreated,
}: {
  experiment: string;
  onClose: () => void;
  onCreated: () => void;
}) {
  const [mode, setMode] = useState("throughput");
  const [manifest, setManifest] = useState(
    JSON.stringify(manifestTemplate, null, 2),
  );
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await post(`/api/v1/experiments/${experiment}/runs`, {
        mode,
        manifest: JSON.parse(manifest),
      });
      onCreated();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title="Freeze a run manifest" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBox message={error} />
        <label>
          Mode
          <select value={mode} onChange={(e) => setMode(e.target.value)}>
            <option value="throughput">
              Throughput — borrow spare capacity
            </option>
            <option value="benchmark">Benchmark — fixed method limits</option>
            <option value="isolation">
              Isolation — exclusive authorized resources
            </option>
          </select>
        </label>
        <label>
          Manifest (JSON)
          <textarea
            className="code-editor"
            rows={15}
            value={manifest}
            onChange={(e) => setManifest(e.target.value)}
          />
        </label>

        <div className="modal-actions">
          <button className="button" disabled={busy}>
            {busy ? "Creating…" : "Create immutable run"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
function FinishRun({ id, onClose }: { id: string; onClose: () => void }) {
  const [wall, setWall] = useState("");
  const [samples, setSamples] = useState("");
  const [error, setError] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await post(`/api/v1/runs/${id}/finish`, {
        wall_ms: Number(wall),
        samples: Number(samples),
        status: "completed",
      });
      onClose();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  return (
    <Modal title="Record client result" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBox message={error} />
        <label>
          Client wall time (ms)
          <input
            type="number"
            required
            min="0"
            step="any"
            value={wall}
            onChange={(e) => setWall(e.target.value)}
          />
        </label>
        <label>
          Task samples
          <input
            type="number"
            required
            min="0"
            value={samples}
            onChange={(e) => setSamples(e.target.value)}
          />
        </label>
        <p className="muted">Finishing closes this run to new calls.</p>
        <div className="modal-actions">
          <button className="button">Finish run</button>
        </div>
      </form>
    </Modal>
  );
}
type Batch = {
  id: string;
  status: string;
  total: number;
  counts: Record<string, number>;
  created_at: string;
};
export function BatchModal({ onClose }: { onClose: () => void }) {
  const [file, setFile] = useState<File>();
  const [error, setError] = useState("");
  const [result, setResult] = useState("");
  const [run, setRun] = useState("");
  const [method, setMethod] = useState("");
  const [busy, setBusy] = useState(false);
  const [idem] = useState(() => crypto.randomUUID());
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!file) return;
    setBusy(true);
    try {
      const body = await file.text();
      const res = await api<{ id: string }>("/api/v1/batches", {
        method: "POST",
        body,
        headers: {
          "Content-Type": "application/x-ndjson",
          "Idempotency-Key": idem,
          "X-Run-ID": run,
          "X-Method-ID": method,
        },
      });
      setResult(res.id);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title="Submit batch" onClose={onClose}>
      <ErrorBox message={error} />
      {result ? (
        <BatchStatus id={result} />
      ) : (
        <form onSubmit={submit}>
          <div className="upload-zone">
            <Icon name="requests" size={32} />
            <h3>JSONL file</h3>
            <p>10,000 items max · 32 MiB · Non-streaming</p>
            <input
              aria-label="JSONL batch file"
              type="file"
              accept=".jsonl,.ndjson"
              required
              onChange={(e) => setFile(e.target.files?.[0])}
            />
          </div>
          <div className="form-grid">
            <label>
              Run ID (optional)
              <input value={run} onChange={(e) => setRun(e.target.value)} />
            </label>
            <label>
              Method ID
              <input
                value={method}
                onChange={(e) => setMethod(e.target.value)}
                placeholder="baseline"
              />
            </label>
          </div>
          <details>
            <summary>JSONL example</summary>
            <pre className="small">
              {JSON.stringify({
                custom_id: "q001",
                endpoint: "/v1/chat/completions",
                body: {
                  model: "mock-chat",
                  messages: [{ role: "user", content: "2+2?" }],
                },
              })}
            </pre>
          </details>

          <div className="modal-actions">
            <button className="button" disabled={!file || busy}>
              {busy ? "Validating and submitting…" : "Submit batch"}
            </button>
          </div>
        </form>
      )}
    </Modal>
  );
}
export function BatchStatus({ id }: { id: string }) {
  const [revision, setRevision] = useState(0);
  const { data, error } = useData<Batch>(`/api/v1/batches/${id}`, revision);
  const [actionError, setActionError] = useState("");
  const action = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      setRevision((x) => x + 1);
    } catch (e) {
      setActionError((e as Error).message);
    }
  };
  return (
    <>
      <ErrorBox message={error || actionError} />
      {!data ? (
        <Loading />
      ) : (
        <>
          <div className="detail-summary">
            <Badge value={data.status} />
            <code>{id}</code>
          </div>
          <div className="timing-grid">
            <div>
              <span>Total items</span>
              <strong>{data.total}</strong>
            </div>
            {Object.entries(data.counts).map(([k, v]) => (
              <div key={k}>
                <span>{k}</span>
                <strong>{v}</strong>
              </div>
            ))}
          </div>
          <div className="modal-actions">
            <button
              className="button secondary"
              onClick={() => setRevision((x) => x + 1)}
            >
              Refresh
            </button>
            {["running", "cancelling"].includes(data.status) ? (
              <button
                className="button danger"
                onClick={() =>
                  action(() =>
                    api(`/api/v1/batches/${id}/cancel`, { method: "POST" }),
                  )
                }
              >
                Cancel batch
              </button>
            ) : (
              <button
                className="button"
                onClick={() =>
                  action(() =>
                    download(
                      `/api/v1/batches/${id}/results?limit=1000`,
                      "batch-results.json",
                    ),
                  )
                }
              >
                Download first 1,000 results
              </button>
            )}
          </div>
        </>
      )}
    </>
  );
}

function RunLedger({ run }: { run: Run }) {
  const [status, setStatus] = useState(""),
    [method, setMethod] = useState(""),
    [request, setRequest] = useState(""),
    [cursor, setCursor] = useState(""),
    [error, setError] = useState("");
  const filter = `run_id=${encodeURIComponent(run.id)}&state=${encodeURIComponent(status)}&method=${encodeURIComponent(method)}`;
  const { data, error: readError } = useData<{
    data: RequestRecord[];
    next_cursor: string;
  }>(
    `/api/v1/requests?${filter}&limit=20&cursor=${encodeURIComponent(cursor)}`,
  );
  async function exportFiltered() {
    try {
      await download(
        `/api/v1/experiments/${run.experiment_id}/export?${filter}`,
        `socpool-${run.id}-filtered.jsonl`,
      );
    } catch (e) {
      setError((e as Error).message);
    }
  }
  return (
    <section>
      <div className="panel-heading">
        <h3>Run request ledger</h3>
        <button className="text-button" onClick={exportFiltered}>
          Export these filters
        </button>
      </div>
      <div className="toolbar">
        <label>
          Run outcome
          <select
            aria-label="Run outcome"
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
              "cancelled",
              "expired",
            ].map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
        </label>
        <label>
          Method
          <input
            value={method}
            placeholder="All methods"
            onChange={(e) => {
              setMethod(e.target.value);
              setCursor("");
            }}
          />
        </label>
      </div>
      <ErrorBox message={error || readError} />
      <RequestTable requests={data?.data || []} onSelect={setRequest} />
      <div className="pagination">
        <button
          className="text-button"
          disabled={!cursor}
          onClick={() => setCursor("")}
        >
          First page
        </button>
        <button
          className="text-button"
          disabled={!data?.next_cursor}
          onClick={() => setCursor(data!.next_cursor)}
        >
          More requests
        </button>
      </div>
      {request && <RequestDetail id={request} onClose={() => setRequest("")} />}
    </section>
  );
}
