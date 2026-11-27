import { useState } from "react";
import { Icon } from "./UI";
type Theme = "dark" | "light";
const storageKey = "socpool.appearance";
function apply(theme: Theme) {
  document.documentElement.dataset.theme = theme;
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", theme === "dark" ? "#111214" : "#fafafa");
}
let initialTheme: Theme = "dark";
try {
  if (localStorage.getItem(storageKey) === "light") initialTheme = "light";
} catch {
  /* Browser storage may be disabled; the control remains usable. */
}
apply(initialTheme);
export function Appearance() {
  const [theme, setTheme] = useState<Theme>(
    () => document.documentElement.dataset.theme as Theme,
  );
  const next = theme === "dark" ? "light" : "dark";
  return (
    <button
      className="appearance-control"
      aria-label={`Switch to ${next} theme`}
      title={`Switch to ${next} theme`}
      onClick={() => {
        apply(next);
        setTheme(next);
        try {
          localStorage.setItem(storageKey, next);
        } catch {
          /* Session-only preference. */
        }
      }}
    >
      <Icon name={theme === "dark" ? "sun" : "moon"} size={16} />
      <span>{theme === "dark" ? "Dark" : "Light"}</span>
    </button>
  );
}
