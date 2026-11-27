import { useCallback, useEffect, useRef, useState } from "react";
import { RefreshQueue } from "./refresh";
import type { components } from "./schema";
export type RequestRecord = components["schemas"]["Request"];
export type Attempt = components["schemas"]["Attempt"];
export type Grant = components["schemas"]["Grant"];
export type Experiment = components["schemas"]["Experiment"];
export type Run = components["schemas"]["Run"];
export type Stats = components["schemas"]["Stats"];
export type Principal = {
  tenant_id: string;
  name: string;
  role: string;
  email?: string;
};
export type Me = {
  principal: Principal;
  csrf: string;
  profile: string;
  policy_hash: string;
};
let csrf = "";
export function setCSRF(value: string) {
  csrf = value;
}
export class APIError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}
export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch(path, {
    ...init,
    credentials: "same-origin",
    headers: {
      "Content-Type": "application/json",
      "X-CSRF-Token": csrf,
      ...init.headers,
    },
  });
  if (!res.ok) {
    const v = await res.json().catch(() => ({}));
    if (res.status === 401) window.dispatchEvent(new Event("session-expired"));
    throw new APIError(
      res.status,
      v.error?.code || "request_failed",
      v.error?.message || `Request failed (${res.status})`,
    );
  }
  if (res.status === 204) return undefined as T;
  return res.json();
}
export const post = <T>(path: string, body: unknown) =>
  api<T>(path, { method: "POST", body: JSON.stringify(body) });
export function useData<T>(
  path: string | (() => string),
  revision = 0,
  cooldown = 0,
  manual = 0,
) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const previousManual = useRef(manual);
  const queue = useRef<RefreshQueue | null>(null);
  const reload = useCallback(() => queue.current?.refresh(true), []);
  useEffect(() => {
    const reads = new RefreshQueue(async (signal) => {
      setLoading(true);
      const controller = new AbortController();
      const abort = () => controller.abort();
      signal.addEventListener("abort", abort, { once: true });
      const timeout = window.setTimeout(abort, 120000);
      try {
        const result = await api<T>(
          typeof path === "function" ? path() : path,
          { signal: controller.signal },
        );
        if (!signal.aborted) {
          setData(result);
          setError("");
        }
      } catch (e) {
        if (!signal.aborted)
          setError(
            controller.signal.aborted
              ? "Request timed out. Refresh to retry."
              : (e as Error).message,
          );
      } finally {
        clearTimeout(timeout);
        signal.removeEventListener("abort", abort);
        if (!signal.aborted) setLoading(false);
      }
    }, cooldown);
    queue.current = reads;
    return () => {
      reads.dispose();
      queue.current = null;
    };
  }, [path, cooldown]);
  useEffect(() => {
    queue.current?.refresh(previousManual.current !== manual);
    previousManual.current = manual;
  }, [path, cooldown, revision, manual]);
  return { data, error, loading, reload };
}
export async function download(path: string, name: string) {
  const res = await fetch(path, { credentials: "same-origin" });
  if (res.status === 202) {
    const pending = await res.json();
    if (!pending.export_id) throw new Error("Results are still being prepared");
    for (let i = 0; i < 120; i++) {
      await new Promise((resolve) => setTimeout(resolve, 1000));
      const state = await api<{ status: string }>(
        `/api/v1/exports/${pending.export_id}`,
      );
      if (state.status === "failed")
        throw new Error(
          "Export exceeded the configured limit. Select a smaller time window.",
        );
      if (state.status === "ready")
        return download(`/api/v1/exports/${pending.export_id}/content`, name);
    }
    throw new Error("Export is still running. Reopen it from the API.");
  }
  if (!res.ok) throw new Error(`Export failed (${res.status})`);
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
export const number = (n: number | null | undefined) =>
  n == null
    ? "—"
    : new Intl.NumberFormat("en-SG", { maximumFractionDigits: 1 }).format(n);
export const duration = (n: number | null | undefined) =>
  n == null
    ? "Not observed"
    : n >= 1000
      ? `${number(n / 1000)} s`
      : `${number(n)} ms`;
export const short = (s: string) => s.slice(0, 8);
export const timestamp = (s: string) =>
  new Date(s).toLocaleString("en-SG", {
    timeZone: "Asia/Singapore",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
