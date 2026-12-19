type AnalyticsParams = Record<string, string>;

declare global {
  interface Window {
    gtag?: (command: "event", name: string, params: AnalyticsParams) => void;
  }
}

function analyticsUrl(value: string): string {
  if (!value) return "";
  const url = new URL(value);
  url.searchParams.delete("fen");
  url.searchParams.delete("room");
  url.hash = "";
  return url.href;
}

function trackEvent(name: string, params: AnalyticsParams): void {
  if (typeof window === "undefined" || typeof window.gtag !== "function")
    return;

  try {
    window.gtag("event", name, {
      ...params,
      page_location: analyticsUrl(window.location.href),
      page_referrer: analyticsUrl(document.referrer),
    });
  } catch {
    // Analytics must not interrupt the UI or gameplay.
  }
}

export function trackGameStarted(mode: "online" | "computer"): void {
  trackEvent("game_started", { game_mode: mode });
}

export function trackControl(surface: string, control: string): void {
  trackEvent("ui_action", { ui_surface: surface, control_name: control });
}

export function trackControlClick(event: MouseEvent): void {
  if (!(event.target instanceof Element)) return;
  const control = event.target.closest<HTMLElement>("[data-analytics-control]");
  if (!control || control.matches(":disabled, [aria-disabled='true']")) return;
  if (
    event.type === "auxclick" &&
    (event.button !== 1 || !control.matches("a"))
  )
    return;

  const surface = control.closest<HTMLElement>("[data-analytics-surface]")
    ?.dataset.analyticsSurface;
  const name = control.dataset.analyticsControl;
  if (surface && name) trackControl(surface, name);
}
