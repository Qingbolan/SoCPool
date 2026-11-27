import { useEffect, useRef, type ReactNode } from "react";
export function Icon({ name, size = 20 }: { name: string; size?: number }) {
  const paths: Record<string, ReactNode> = {
    pause: <path strokeWidth="3.5" d="M8 5v14M16 5v14" />,
    play: <path d="M6 4 19 12 6 20Z" fill="currentColor" />,
    sun: (
      <>
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5" />
      </>
    ),
    moon: <path d="M20 15.5A8.5 8.5 0 0 1 8.5 4 8.5 8.5 0 1 0 20 15.5Z" />,
    overview: (
      <>
        <rect x="3" y="3" width="7" height="7" />
        <rect x="14" y="3" width="7" height="7" />
        <rect x="3" y="14" width="7" height="7" />
        <rect x="14" y="14" width="7" height="7" />
      </>
    ),
    requests: (
      <>
        <path d="M4 5h16M4 12h16M4 19h16" />
        <path d="M8 3v4M16 10v4M10 17v4" />
      </>
    ),
    experiments: (
      <>
        <path d="M9 3h6M10 3v7L4 20h16l-6-10V3M7 15h10" />
      </>
    ),
    reports: (
      <>
        <path d="M5 3h11l3 3v15H5zM9 9h6M9 13h6M9 17h4" />
      </>
    ),
    grants: (
      <>
        <path d="M4 7h16v12H4zM8 7V4h8v3M4 12h16M10 12v3h4v-3" />
      </>
    ),
    arrow: <path d="m8 5 7 7-7 7" />,
    refresh: (
      <>
        <path d="M20 10a8 8 0 1 0-2 8M20 4v6h-6" />
      </>
    ),
    plus: <path d="M12 4v16M4 12h16" />,
    download: (
      <>
        <path d="M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5" />
      </>
    ),
    close: <path d="m6 6 12 12M18 6 6 18" />,
    clock: (
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M12 7v5l3 2" />
      </>
    ),
    check: <path d="m5 12 4 4L19 6" />,
    logout: (
      <>
        <path d="M10 4H4v16h6M9 12h12m-5-5 5 5-5 5" />
      </>
    ),
  };
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      {paths[name] || paths.overview}
    </svg>
  );
}
export function Badge({ value }: { value: string }) {
  const tone = [
    "succeeded",
    "completed",
    "active",
    "ready",
    "sent",
    "complete",
  ].includes(value)
    ? "green"
    : [
          "failed",
          "unknown",
          "partial",
          "revoked",
          "unavailable",
          "delivery_unknown",
        ].includes(value)
      ? "red"
      : ["queued", "retry_wait", "paused", "cancelling"].includes(value)
        ? "amber"
        : "blue";
  return (
    <span className={`badge ${tone}`}>
      <span className="status-dot" />
      {value.replaceAll("_", " ")}
    </span>
  );
}
export function Empty({
  title,
  children,
  action,
}: {
  title: string;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="empty">
      <div className="empty-mark">
        <Icon name="experiments" size={28} />
      </div>
      <h3>{title}</h3>
      {children && <p>{children}</p>}
      {action}
    </div>
  );
}
export function ErrorBox({ message }: { message: string }) {
  return message ? (
    <div className="error" role="alert">
      {message}
    </div>
  ) : null;
}
export function Loading() {
  return (
    <div className="loading" role="status">
      <span className="spinner" /> Loading…
    </div>
  );
}
export function Modal({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    ref.current?.showModal();
    const d = ref.current;
    const cancel = (e: Event) => {
      e.preventDefault();
      onClose();
    };
    d?.addEventListener("cancel", cancel);
    return () => d?.removeEventListener("cancel", cancel);
  }, [onClose]);
  return (
    <dialog ref={ref} className="modal">
      <div className="modal-heading">
        <h2>{title}</h2>
        <button className="icon-button" aria-label="Close" onClick={onClose}>
          <Icon name="close" />
        </button>
      </div>
      {children}
    </dialog>
  );
}
export function PageHeading({
  title,
  actions,
}: {
  title: string;
  actions?: ReactNode;
}) {
  return (
    <div className="page-heading">
      <h1>{title}</h1>
      <div className="actions">{actions}</div>
    </div>
  );
}
export function Stat({
  label,
  value,
  unit,
  note,
  detail,
}: {
  label: string;
  value: ReactNode;
  unit?: string;
  note?: string;
  detail?: string;
}) {
  return (
    <div className="stat" title={detail}>
      <span className="stat-label">{label}</span>
      <div className="stat-value">
        {value}
        {unit && <span>{unit}</span>}
      </div>
      {note && <span className="stat-note">{note}</span>}
      {detail && <span className="sr-only">{detail}</span>}
    </div>
  );
}
