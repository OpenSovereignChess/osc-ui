import { createRoot } from "solid-js";
import { renderToString as renderHtml } from "solid-js/web";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { GameProvider } from "../../provider/GameProvider.tsx";
import Container from "./Container.tsx";
import { useGameSession } from "../../session/useGameSession.ts";
import { serverFixtures as fixtures } from "../../session/serverFixtures.testData.ts";
import type { RoomMove } from "../../online/protocol.ts";
import EditorShell from "../../editor/EditorShell.tsx";

// Exercise reactive room updates while rendering markup without DOM lifecycles.
vi.mock("solid-js", async () => ({
  ...(await vi.importActual<typeof import("solid-js")>(
    "solid-js/dist/solid.js",
  )),
  onMount: () => undefined,
}));
vi.mock("solid-js/store", () =>
  vi.importActual<typeof import("solid-js/store")>(
    "solid-js/store/dist/store.js",
  ),
);

function renderToString(render: Parameters<typeof renderHtml>[0]): string {
  return createRoot((dispose) => {
    try {
      return renderHtml(render);
    } finally {
      dispose();
    }
  });
}

beforeEach(() => vi.stubGlobal("window", {}));
afterEach(() => vi.unstubAllGlobals());

test("Play renders real Moves and Actions tabs with live player telemetry", () => {
  const html = renderToString(() => (
    <GameProvider>
      <Container showBoardTelemetry />
    </GameProvider>
  ));

  expect(html.match(/role="tablist"/g)).toHaveLength(1);
  expect(html.match(/role="tab"/g)).toHaveLength(2);
  expect(html).toContain("Moves");
  expect(html).toContain("Actions");
  expect(html).toContain("No moves yet.");
  expect(html).toContain('aria-label="Move history"');
  expect(html).toContain('aria-label="History navigation"');
  expect(html).toContain('aria-label="Go to first position"');
  expect(html).toContain('aria-label="Go to previous move"');
  expect(html).toContain('aria-label="Go to next move"');
  expect(html).toContain('aria-label="Return to live position"');
  expect(html).toContain('class="game-history-announcement" role="status"');
  expect(html).toContain('aria-label="Castle"');
  expect(html).toContain('aria-label="Defect"');
  expect(html).toContain('aria-label="Opponent board telemetry"');
  expect(html).toContain('aria-label="Current player board telemetry"');
  expect(html).not.toContain("12-regime matrix");
});

test.each([0, 1])(
  "loaded history renders selectable moves and navigation at index %s",
  (index) => {
    const fixture = fixtures[0];
    const LoadedBoard = () => {
      const session = useGameSession();
      session.setOnlineSeat("player1");
      session.applyServerMoves(
        [fixture.move as RoomMove],
        { ...fixture.move.position, status: "check" },
        fixture.before,
      );
      session.viewHistory(index);
      return <Container showBoardTelemetry />;
    };
    const html = renderToString(() => (
      <GameProvider>
        <LoadedBoard />
      </GameProvider>
    ));
    expect(html).toContain('aria-label="View move 1, player 1"');
    expect(html).toContain(fixture.move.notation);
    if (index === 0) {
      expect(html).not.toContain('aria-current="step"');
      expect(html).not.toContain("In check");
    } else {
      expect(html).toContain('aria-current="step"');
      expect(html).toContain("In check");
    }
  },
);

test("editor board-only mode renders no game panel or player telemetry", () => {
  const html = renderToString(() => <EditorShell />);

  expect(html).toContain("Analyze position");
  expect(html).toContain('class="editor-board-frame"');
  expect(html).not.toContain('class="game-panel"');
  expect(html).not.toContain('class="game-telemetry-strip');
});
