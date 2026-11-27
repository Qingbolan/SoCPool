// Each query owns one read and at most one pending refresh. Only a change
// of query or disposal cancels a read that can still produce useful data.
export class RefreshQueue {
  private active?: AbortController;
  private pending = false;
  private disposed = false;
  private timer?: ReturnType<typeof setTimeout>;
  private next = 0;
  private readonly read: (signal: AbortSignal) => Promise<void>;
  private readonly cooldown: number;

  constructor(read: (signal: AbortSignal) => Promise<void>, cooldown = 0) {
    this.read = read;
    this.cooldown = cooldown;
  }

  refresh = (immediate = false) => {
    if (this.disposed) return;
    if (this.active) {
      this.pending = true;
      return;
    }
    if (this.timer !== undefined) {
      if (!immediate) return;
      clearTimeout(this.timer);
      this.timer = undefined;
    }
    const delay = this.next - performance.now();
    if (!immediate && delay > 0) {
      this.timer = setTimeout(() => {
        this.timer = undefined;
        this.refresh(true);
      }, delay);
      return;
    }
    this.active = new AbortController();
    void this.read(this.active.signal).finally(() => {
      this.active = undefined;
      this.next = performance.now() + this.cooldown;
      if (this.pending) {
        this.pending = false;
        this.refresh();
      }
    });
  };

  dispose() {
    this.disposed = true;
    clearTimeout(this.timer);
    this.active?.abort();
  }
}
