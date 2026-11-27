import { useEffect, useRef, useState } from "react";
import {
  number,
  duration,
  type Grant,
  type RequestRecord,
  type Stats,
} from "../api";
import { Badge, Icon, Stat } from "../components/UI";
import { RequestTable } from "../requests/Requests";
export type Dashboard = {
  as_of: string;
  snapshot_version: string;
  stats: Stats;
  pool: {
    status: string;
    reason?: string;
    queued: number;
    inflight: number;
    max_inflight: number;
    worker_available: number;
  };
  contribution: {
    self: number;
    borrowed: number;
    lent: number;
    project_used: number;
    consumption: number;
    contribution: number;
  };
  grants: Grant[];
  requests: RequestRecord[];
  buckets: Record<string, { at: string; starts: number; completed: number }>;
  timezone: string;
};
function Trend({ data }: { data: Dashboard }) {
  const container = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(720);
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) =>
      setWidth(Math.max(240, entry.contentRect.width)),
    );
    if (container.current) observer.observe(container.current);
    return () => observer.disconnect();
  }, []);
  const left = 38,
    right = width - 18;
  const timeTicks = width < 420 ? [0, 0.5, 1] : [0, 0.25, 0.5, 0.75, 1];
  const entries = Object.values(data.buckets).sort((a, b) =>
    a.at.localeCompare(b.at),
  );
  const from = new Date(data.stats.filter.from).getTime();
  const to = new Date(data.stats.filter.to).getTime();
  const n = Math.max(2, Math.min(60, Math.ceil((to - from) / 60000)));
  const values = Array.from({ length: n }, (_, i) => {
    const at = from + ((to - from) * i) / n;
    const items = entries.filter((b) => {
      const t = new Date(b.at).getTime();
      return t >= at && t < at + (to - from) / n;
    });
    return {
      start: items.reduce((s, x) => s + x.starts, 0) / ((to - from) / n / 1000),
      end:
        items.reduce((s, x) => s + x.completed, 0) / ((to - from) / n / 1000),
    };
  });
  const ceiling = Math.max(1, ...values.map((x) => Math.max(x.start, x.end)));
  const line = (key: "start" | "end") =>
    values
      .map(
        (v, i) =>
          `${i === 0 ? "M" : "L"}${left + (i / (n - 1)) * (right - left)},${190 - (v[key] / ceiling) * 150}`,
      )
      .join(" ");
  return (
    <div className="chart-wrap" ref={container}>
      <svg
        viewBox={`0 0 ${width} 235`}
        role="img"
        aria-label="Your attempts started and completed per second, averaged in time buckets, with a zero baseline"
      >
        {[0, 0.25, 0.5, 0.75, 1].map((t) => (
          <g key={t}>
            <line
              x1={left}
              x2={right}
              y1={190 - t * 150}
              y2={190 - t * 150}
              stroke="var(--border)"
              strokeDasharray="3 5"
            />
            <text x={left - 10} y={194 - t * 150} textAnchor="end">
              {number(ceiling * t)}
            </text>
          </g>
        ))}
        <path
          d={`${line("start")} L${right},190 L${left},190 Z`}
          fill="var(--chart-start)"
          opacity="0.07"
        />
        <path
          d={line("start")}
          stroke="var(--chart-start)"
          strokeWidth="2.5"
          fill="none"
        />
        <path
          d={line("end")}
          stroke="var(--chart-end)"
          strokeWidth="2"
          fill="none"
          strokeDasharray="4 3"
        />
        {timeTicks.map((t) => (
          <text
            key={t}
            x={left + t * (right - left)}
            y="220"
            textAnchor="middle"
          >
            {new Date(from + (to - from) * t).toLocaleTimeString("en-SG", {
              timeZone: "Asia/Singapore",
              hour: "2-digit",
              minute: "2-digit",
              hour12: false,
            })}
          </text>
        ))}
      </svg>
      {entries.length === 0 && (
        <span className="chart-empty">No attempts in this window</span>
      )}
    </div>
  );
}
export function Overview({
  data,
  onRequest,
  onNavigate,
}: {
  data: Dashboard;
  onRequest: (id: string) => void;
  onNavigate: (page: string) => void;
}) {
  const c = data.stats.counts;
  return (
    <>
      <div className="stats-strip">
        <Stat
          label="Logical calls"
          value={number(c.logical_calls)}
          detail={`Attempts started · ${number(c.attempt_starts)}`}
        />
        <Stat
          label="Successful calls"
          value={
            data.stats.success_rate == null
              ? "—"
              : number(data.stats.success_rate * 100)
          }
          unit="%"
          detail={`${number(c.succeeded)} of ${number(c.logical_calls)}`}
        />
        <Stat
          label="Upstream p95"
          value={duration(data.stats.latency.p95)}
          detail={`${data.stats.latency.observed} observed · ${data.stats.latency.missing} missing`}
        />
        <Stat
          label="Pool queue"
          value={number(data.pool.queued)}
          detail={`${data.pool.inflight} / ${data.pool.max_inflight} in flight`}
        />
      </div>
      <div className="overview-grid">
        <section className="panel trend-panel">
          <div className="panel-heading">
            <div>
              <h2>Inference activity</h2>
            </div>
            <div className="legend">
              <span>Attempts/s</span>
              <span>
                <i className="navy" />
                Started
              </span>
              <span>
                <i className="teal" />
                Succeeded
              </span>
            </div>
          </div>
          <Trend data={data} />
        </section>
        <section className="panel pool-panel">
          <div className="panel-heading">
            <div>
              <h2>Shared capacity</h2>
            </div>
            <Badge value={data.pool.status} />
          </div>
          {data.pool.reason && (
            <div className="error">{data.pool.reason.replaceAll("_", " ")}</div>
          )}
          <div className="capacity">
            <span>
              {data.grants.filter((x) => x.status === "active").length}
              <small> / {data.grants.length}</small>
            </span>
            <p>Active resources</p>
          </div>
          <div className="capacity-bar">
            {data.grants.map((g) => (
              <span
                key={g.id}
                className={g.status === "active" ? "active" : ""}
              />
            ))}
          </div>
          <dl className="definition">
            <div>
              <dt>Available slots</dt>
              <dd>{data.pool.worker_available}</dd>
            </div>
            <div>
              <dt>Queued</dt>
              <dd>{data.pool.queued}</dd>
            </div>
            <div>
              <dt>Scheduling</dt>
              <dd>Tenant round robin</dd>
            </div>
          </dl>
          <button className="text-button" onClick={() => onNavigate("grants")}>
            Resources <Icon name="arrow" size={14} />
          </button>
        </section>
      </div>
      <section className="contribution-band">
        <div>
          <strong>{number(data.contribution.consumption)}</strong>
          <span>Attempts consumed</span>
          <small>
            {data.contribution.self} own · {data.contribution.borrowed} borrowed
            · {data.contribution.project_used} project
          </small>
        </div>
        <div>
          <strong>{number(data.contribution.contribution)}</strong>
          <span>Attempts contributed</span>
          <small>
            {data.contribution.self} own · {data.contribution.lent} lent to
            others
          </small>
        </div>
      </section>
      <section className="panel">
        <div className="panel-heading">
          <div>
            <h2>Recent requests</h2>
          </div>
          <button
            className="text-button"
            onClick={() => onNavigate("requests")}
          >
            View all <Icon name="arrow" size={14} />
          </button>
        </div>
        <RequestTable requests={data.requests} onSelect={onRequest} />
      </section>
    </>
  );
}
