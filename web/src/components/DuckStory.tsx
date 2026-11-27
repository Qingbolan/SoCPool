import type { LoginResult } from "../../animation/story.mjs";
import {
  useImperativeHandle,
  type Ref,
  useEffect,
  useRef,
  useState,
} from "react";
import { Appearance } from "./Appearance";
import { Icon } from "./UI";
import { DuckDirector } from "./DuckDirector";
import "./login.css";

const preference = "(prefers-reduced-motion: reduce)";
export type DuckFeedback = { react(result: LoginResult): Promise<void> };
export function DuckStory({
  privateEntry,
  ref,
}: {
  privateEntry: boolean;
  ref?: Ref<DuckFeedback>;
}) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const director = useRef<DuckDirector | null>(null);
  useImperativeHandle(
    ref,
    () => ({
      react: (result) => director.current?.react(result) ?? Promise.resolve(),
    }),
    [],
  );
  const away = useRef(privateEntry);
  const [playing, setPlaying] = useState(() => !matchMedia(preference).matches);
  const [status, setStatus] = useState<"poster" | "ready" | "unavailable">(
    "poster",
  );
  useEffect(() => {
    const media = matchMedia(preference);
    const update = () => setPlaying(!media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  useEffect(() => {
    away.current = privateEntry;
    director.current?.setPrivate(privateEntry);
  }, [privateEntry]);
  useEffect(() => {
    director.current?.setEnabled(playing);
  }, [playing]);
  const load = status === "ready" || (playing && status === "poster");
  useEffect(() => {
    const element = canvas.current;
    if (!load || !element) return;
    let cancelled = false;
    const unavailable = () => {
      if (!cancelled) setStatus("unavailable");
    };
    element.addEventListener("webglcontextlost", unavailable);
    async function mount(target: HTMLCanvasElement) {
      const { createStory } = await import("../../animation/story.mjs");
      if (cancelled) return;
      const story = await createStory(target, "/duck-set.webp", 1280);
      if (cancelled) {
        story.dispose();
        return;
      }
      director.current = new DuckDirector(target, story, away.current);
      setStatus("ready");
    }
    mount(element).catch(unavailable);
    return () => {
      cancelled = true;
      element.removeEventListener("webglcontextlost", unavailable);
      director.current?.dispose();
      director.current = null;
    };
  }, [load]);
  const label = playing ? "Pause animation" : "Play animation";
  return (
    <>
      <div className="duck-scene" aria-hidden="true">
        {status !== "ready" && (
          <img
            src={privateEntry ? "/duck-away.webp" : "/duck-lab.webp"}
            alt=""
          />
        )}
        <canvas
          width="1280"
          height="800"
          ref={canvas}
          style={{ opacity: status === "ready" ? 1 : 0 }}
        />
      </div>
      <div className="login-tools">
        {status !== "unavailable" && (
          <button
            type="button"
            className="appearance-control"
            onClick={() => setPlaying(!playing)}
            aria-label={label}
            title={label}
          >
            <Icon name={playing ? "pause" : "play"} size={16} />
          </button>
        )}
        <Appearance />
      </div>
    </>
  );
}
