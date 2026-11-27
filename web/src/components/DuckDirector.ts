import type { Story, Reaction, LoginResult } from "../../animation/story.mjs";

const clamp = (value: number) => Math.min(1, Math.max(0, value));
const ease = (v: number) => v * v * (3 - 2 * v);

type Pose = "private" | "turning" | "watching" | "studying";

const durations: Record<Reaction["name"], number> = {
  headphones: 1430,
  scholar: 1220,
  sprout: 1250,
  success: 1070,
  rejected: 1050,
};
type Playback = {
  name: Reaction["name"];
  started: number;
  timer: number;
  resolve?: () => void;
};

// Only focus state and login outcomes cross the form boundary.
export class DuckDirector {
  private frame = 0;
  private lastTime = 0;
  private phase = 0;
  private turn = 0;
  private enabled = true;
  private away = false;
  private playback?: Playback;
  private hoverPending = false;
  private cursor = { x: 0, y: 0, until: 0 };
  private gaze = { x: 0, y: 0, weight: 0 };
  private size: ResizeObserver;
  private detail = 1;
  private slowFrames = 0;

  constructor(
    private canvas: HTMLCanvasElement,
    private story: Story,
    away: boolean,
  ) {
    this.away = away;
    this.turn = Number(away);
    canvas.addEventListener("pointerdown", this.keepFocus);
    canvas.addEventListener("click", this.click);
    this.size = new ResizeObserver(this.resize);
    this.size.observe(canvas);
    document.addEventListener("visibilitychange", this.schedule);
    window.addEventListener("pointermove", this.track, { passive: true });
    window.addEventListener("pointerdown", this.track, { passive: true });
    window.addEventListener("blur", this.clear);
    document.documentElement.addEventListener("pointerleave", this.clear);
    this.paint();
    this.schedule();
  }
  private resize = () => {
    const rect = this.canvas.getBoundingClientRect();
    const width = Math.max(rect.width, 1.6 * rect.height);
    this.story.resize(
      8 *
        Math.round(
          Math.max(
            720,
            Math.min(1920, width * devicePixelRatio) * this.detail,
          ) / 8,
        ),
    );
    if (!this.enabled || this.turn === 1) this.paint();
  };
  private point(e: MouseEvent) {
    const r = this.canvas.getBoundingClientRect();
    const width = Math.max(r.width, 1.6 * r.height),
      height = width / 1.6;
    // Account for the same left-anchored cover crop used by the canvas.
    const top = r.top + (r.height - height) * 0.42;
    return {
      x: (2 * (e.clientX - r.left)) / width - 1,
      y: 1 - (2 * (e.clientY - top)) / height,
    };
  }
  private get responding() {
    return (
      this.playback?.name === "success" || this.playback?.name === "rejected"
    );
  }
  private get turnedAway() {
    return this.away && this.playback?.name !== "success";
  }
  private keepFocus = (e: PointerEvent) => {
    if (!this.away) return;
    const { x, y } = this.point(e);
    if (this.story.pick(x, y)) e.preventDefault();
  };
  private click = (e: MouseEvent) => {
    if (!this.enabled || this.away || this.turn > 0 || this.responding) return;
    const { x, y } = this.point(e);
    const duck = this.story.pick(x, y);
    if (duck) this.play(duck);
  };
  private track = (e: PointerEvent) => {
    if (this.away || !this.enabled || this.playback) return;
    Object.assign(this.cursor, this.point(e));
    this.hoverPending = e.target === this.canvas && e.pointerType !== "touch";
    if (!this.hoverPending) this.canvas.style.cursor = "";

    this.cursor.until =
      performance.now() + (e.pointerType === "touch" ? 1650 : 3500);
  };
  private clear = () => {
    this.cursor.until = 0;
    this.hoverPending = false;
    this.canvas.style.cursor = "";
  };
  private stop = () => {
    if (!this.playback) return;
    const { timer, resolve } = this.playback;
    this.playback = undefined;
    clearTimeout(timer);
    delete this.canvas.dataset.reaction;
    resolve?.();
  };
  private play(name: Reaction["name"], resolve?: () => void) {
    this.stop();
    this.clear();
    this.gaze.weight = 0;
    this.canvas.dataset.reaction = name;
    // Bound sign-in latency even if rendering is throttled or suspended.
    const timer = window.setTimeout(() => {
      this.stop();
      if (this.turn === 1) this.paint();
    }, durations[name]);
    this.playback = { name, started: performance.now(), timer, resolve };
    this.schedule();
  }
  react(result: LoginResult): Promise<void> {
    if (!this.enabled || document.hidden) return Promise.resolve();
    return new Promise((resolve) => this.play(result, resolve));
  }
  setPrivate(away: boolean) {
    if (this.away === away) return;
    this.away = away;
    if (away) {
      if (!this.responding) this.stop();
      this.clear();
      this.gaze.weight = 0;
    }
    this.schedule();
    if (!this.enabled) {
      this.turn = Number(away);
      this.paint();
    }
  }
  setEnabled(enabled: boolean) {
    this.enabled = enabled;
    if (!enabled) {
      this.stop();
      this.turn = Number(this.away);
      this.clear();
      this.paint();
    }
    this.schedule();
  }
  private schedule = () => {
    cancelAnimationFrame(this.frame);
    this.lastTime = performance.now();
    if (document.hidden) {
      this.stop();
      this.clear();
      if (this.turn === 1) this.paint();
    }
    if (this.enabled && !document.hidden)
      this.frame = requestAnimationFrame(this.tick);
  };
  private tick = () => {
    if (this.away && this.turn === 1 && !this.playback) return;
    this.frame = requestAnimationFrame(this.tick);
    const now = performance.now();
    const elapsed = now - this.lastTime;
    const active =
      this.playback ||
      this.turn !== Number(this.away) ||
      now < this.cursor.until;
    if (elapsed < (active ? 15 : 32)) return;
    if (elapsed > 68 && this.detail === 1 && ++this.slowFrames === 5) {
      this.detail = elapsed > 160 ? 0.65 : 0.846;
      this.resize();
    }
    this.lastTime = now;
    const dt = Math.min(elapsed / 1000, 0.12);
    this.phase = (this.phase + dt / 12) % 1;
    // A dropped frame must not extend the time spent facing the user.
    const step = elapsed / (this.responding ? 265 : 630);
    this.turn = clamp(this.turn + (this.turnedAway ? step : -step));
    if (this.hoverPending) {
      this.hoverPending = false;
      this.canvas.style.cursor = this.story.pick(this.cursor.x, this.cursor.y)
        ? "pointer"
        : "";
    }
    const speed = 1 - Math.exp(-dt * 17);
    this.gaze.x += (this.cursor.x - this.gaze.x) * speed;
    this.gaze.y += (this.cursor.y - this.gaze.y) * speed;
    const watching = now < this.cursor.until && !this.away;
    this.gaze.weight +=
      (Number(watching) - this.gaze.weight) *
      (watching ? speed : 1 - Math.exp(-dt * 6));
    this.paint(dt);
  };
  private paint(dt?: number) {
    const pose: Pose =
      this.turn === 1
        ? "private"
        : this.turn > 0
          ? "turning"
          : this.gaze.weight > 0.03
            ? "watching"
            : "studying";
    if (this.canvas.dataset.pose !== pose) this.canvas.dataset.pose = pose;
    const current = this.playback;
    const reaction = current && {
      name: current.name,
      t: clamp((performance.now() - current.started) / durations[current.name]),
    };
    this.story.draw(this.phase, this.gaze, ease(this.turn), dt, reaction);
  }
  dispose() {
    cancelAnimationFrame(this.frame);
    this.stop();
    this.canvas.removeEventListener("pointerdown", this.keepFocus);
    this.canvas.removeEventListener("click", this.click);
    this.size.disconnect();
    document.removeEventListener("visibilitychange", this.schedule);
    window.removeEventListener("pointermove", this.track);
    window.removeEventListener("pointerdown", this.track);
    window.removeEventListener("blur", this.clear);
    document.documentElement.removeEventListener("pointerleave", this.clear);
    this.story.dispose();
  }
}
