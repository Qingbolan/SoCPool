import { useState } from "react";
import { api, useData } from "../api";
import { Modal, ErrorBox, Loading } from "./UI";
type Domain = {
  id: string;
  version: number;
  starts_per_second: number;
  max_inflight: number;
  source: string;
};
export function QuotaEditor({
  id,
  onClose,
  onSaved,
}: {
  id: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { data, error } = useData<{ data: Domain[] }>("/api/v1/quota-domains");
  const domain = data?.data.find((d) => d.id === id);
  return (
    <Modal title="Edit quota contract" onClose={onClose}>
      <ErrorBox message={error} />
      {domain ? <QuotaForm domain={domain} onSaved={onSaved} /> : <Loading />}
    </Modal>
  );
}
function QuotaForm({
  domain,
  onSaved,
}: {
  domain: Domain;
  onSaved: () => void;
}) {
  const [rate, setRate] = useState(domain.starts_per_second),
    [slots, setSlots] = useState(domain.max_inflight),
    [source, setSource] = useState(domain.source),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function save() {
    setBusy(true);
    try {
      await api("/api/v1/quota-domains/" + encodeURIComponent(domain.id), {
        method: "PATCH",
        headers: { "If-Match": String(domain.version) },
        body: JSON.stringify({
          starts_per_second: rate,
          max_inflight: slots,
          source,
        }),
      });
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <p>
        <strong>{domain.id}</strong> · version {domain.version}
      </p>
      <p className="muted">
        Affects all linked resources. Frozen runs require a restart.
      </p>
      <ErrorBox message={error} />
      <label>
        Starts per second
        <input
          type="number"
          min="0.001"
          step="any"
          value={rate}
          onChange={(e) => setRate(Number(e.target.value))}
        />
      </label>
      <label>
        Maximum in flight
        <input
          type="number"
          min="1"
          step="1"
          value={slots}
          onChange={(e) => setSlots(Number(e.target.value))}
        />
      </label>
      <label>
        Confirmed quota source
        <input value={source} onChange={(e) => setSource(e.target.value)} />
      </label>
      <div className="modal-actions">
        <button
          className="button"
          disabled={busy || rate <= 0 || slots < 1 || !source.trim()}
          onClick={save}
        >
          Confirm quota change
        </button>
      </div>
    </>
  );
}
