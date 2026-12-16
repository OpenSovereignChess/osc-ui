import { renderToString } from "solid-js/web";
import { expect, test } from "vitest";

import GameTelemetryStrip from "./GameTelemetryStrip.tsx";

test("renders board-area player telemetry without placeholder metadata", () => {
  const html = renderToString(() => (
    <GameTelemetryStrip
      active
      clock="1:05"
      player={{
        side: "player1",
        label: "Player 1",
        currentRegime: "red",
        controlledRegimes: ["red", "cyan"],
        capturedPieces: [{ color: "black", role: "pawn" }],
      }}
    />
  ));

  expect(html).toContain("game-telemetry-strip");
  expect(html).toContain("Player 1");
  expect(html).toContain("1:05");
  expect(html).toContain('aria-label="Player 1 current regime: Red"');
  expect(html).toContain('aria-label="Player 1 controls: Cyan"');
  expect(html).not.toContain('aria-label="Player 1 controls: Red"');
  expect(html).toContain(">RD</span>");
  expect(html).toContain(">CY</span>");
  expect(html).toContain('role="img"');
  expect(html).toContain('tabindex="0"');
  expect(html).not.toContain("data-pattern");
  expect(html).toContain("captured-piece piece pawn black");
  expect(html).not.toContain("Avatar");
  expect(html).not.toContain("Rating");
  expect(html).not.toContain("Material");
  expect(html).not.toContain("Captures unavailable");
});

test("summarizes long capture lists and keeps every piece in the disclosure", () => {
  const html = renderToString(() => (
    <GameTelemetryStrip
      clock="1:05"
      player={{
        side: "player1",
        label: "Player 1",
        currentRegime: "white",
        controlledRegimes: ["cyan", "red"],
        capturedPieces: [
          { color: "black", role: "pawn" },
          { color: "black", role: "pawn" },
          { color: "black", role: "pawn" },
          { color: "red", role: "bishop" },
          { color: "cyan", role: "rook" },
        ],
      }}
    />
  ));

  const [summary, list] = html.split('popover="auto"');
  const target = summary.match(/popovertarget="([^"]+)"/)?.[1];
  expect(target).toBeTruthy();
  expect(summary).toContain(`id="${target}"`);
  expect(summary.replace(/<!--.*?-->/g, "")).toContain(">+2</span>");
  expect(summary).toContain('aria-label="Player 1: 5 captured pieces"');
  expect(summary.match(/__captured-piece\b/g)).toHaveLength(3);
  expect(list.match(/__captured-piece\b/g)).toHaveLength(5);
  expect(list).toContain('aria-label="Captured cyan rook"');
});

test.each([true, false])(
  "distinguishes unavailable capture history from an empty list (%s)",
  (unavailable) => {
    const html = renderToString(() => (
      <GameTelemetryStrip
        clock="0:00"
        player={{
          side: "player1",
          label: "Player 1",
          currentRegime: "white",
          controlledRegimes: ["white"],
          capturedPieces: unavailable ? undefined : [],
        }}
      />
    ));

    expect(html.includes("Captures unavailable")).toBe(unavailable);
    expect(html).not.toContain("controlled armies");
    expect(html).not.toContain("captured-piece piece");
  },
);
