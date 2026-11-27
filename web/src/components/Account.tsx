import { useState } from "react";
import { api, post, timestamp, useData } from "../api";
import { ErrorBox, Modal } from "./UI";
type Token = {
  id: string;
  prefix: string;
  original: boolean;
  expires_at: string | null;
  revoked_at: string | null;
};
export function Account({ onClose }: { onClose: () => void }) {
  const [revision, setRevision] = useState(0),
    [secret, setSecret] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const { data, error: loadError } = useData<{ data: Token[] }>(
    "/api/v1/tokens",
    revision,
  );
  async function create() {
    setBusy(true);
    setError("");
    try {
      const token = await post<{ token: string }>("/api/v1/tokens", {
        expires_days: 90,
      });
      setSecret(token.token);
      setRevision((x) => x + 1);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function revoke(token: Token) {
    if (
      token.original &&
      !window.confirm(
        "Revoke your original SoCPool token? Sessions using this token will end.",
      )
    )
      return;
    try {
      await api("/api/v1/tokens/" + token.id, { method: "DELETE" });
      setRevision((x) => x + 1);
    } catch (e) {
      setError((e as Error).message);
    }
  }
  return (
    <Modal title="API tokens" onClose={onClose}>
      <p className="muted">
        <code>{location.origin}/v1</code> · 90 days
      </p>
      <ErrorBox message={error || loadError} />
      <button className="button" disabled={busy} onClick={create}>
        Create API token
      </button>
      {secret && (
        <div className="notice">
          <strong>Copy now. Shown once.</strong>
          <textarea
            aria-label="New API token"
            readOnly
            value={secret}
            onFocus={(e) => e.target.select()}
          />
        </div>
      )}
      <div className="batch-list">
        {data?.data.map((token) => (
          <div className="window-bar" key={token.id}>
            <span className="mono">{token.prefix}…</span>
            <small>
              {token.revoked_at
                ? "Revoked"
                : token.expires_at
                  ? "Expires " + timestamp(token.expires_at)
                  : token.original
                    ? "Original token"
                    : "No expiry"}
            </small>
            {!token.revoked_at && (
              <button className="text-button" onClick={() => revoke(token)}>
                Revoke
              </button>
            )}
          </div>
        ))}
      </div>
    </Modal>
  );
}
