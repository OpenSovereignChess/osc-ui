import { createRoot } from "solid-js";
import { afterEach, expect, test, vi } from "vitest";
import { serverFixtures } from "../session/serverFixtures.testData.ts";
import { createAnalysisSession } from "./createAnalysisSession.ts";

vi.mock("solid-js", () => vi.importActual("solid-js/dist/solid.js"));

afterEach(() => vi.unstubAllGlobals());

test("analysis sends complete state, preserves confirmed history on failure, and browses without requests", async () => {
  const { before, move } = serverFixtures[0];
  const state = { version: 1, complete: "opaque" };
  const option = before.legalActions!.find(
    ({ action }) =>
      "orig" in action && action.orig === "e2" && action.dest === "e4",
  )!;
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ state, position: before }))
    .mockResolvedValueOnce(
      Response.json({ message: "Try again." }, { status: 429 }),
    )
    .mockResolvedValueOnce(
      Response.json({
        state: { version: 1, complete: "next" },
        position: { ...move.position, notation: move.notation },
      }),
    );
  vi.stubGlobal("window", { location: { origin: "https://example.test" } });
  vi.stubGlobal("fetch", fetch);
  await createRoot(async (dispose) => {
    try {
      const session = createAnalysisSession();
      await session.load();
      const [serverOption] = session
        .options()
        .filter(
          ({ action }) =>
            "orig" in action && action.orig === "e2" && action.dest === "e4",
        );
      expect(serverOption).toEqual(option);

      const rejected = session.play(serverOption);
      expect(session.busy()).toBe(true);
      expect(session.options()).toEqual([]);
      expect(session.play(serverOption)).toBeUndefined();
      await rejected;
      expect(session.error()).toBe("Try again.");
      expect(session.position()?.fen).toBe(before.fen);
      expect(session.pending()).toBeUndefined();
      expect(session.positions()).toHaveLength(1);

      await session.play(serverOption);
      for (const [, request] of fetch.mock.calls.slice(1)) {
        expect(JSON.parse(request.body)).toEqual({
          state,
          action: option.action,
        });
        expect(request.credentials).toBe("omit");
      }
      expect(session.position()?.notation).toBe(move.notation);
      session.setCurrentIndex(0);
      expect(session.position()?.fen).toBe(before.fen);
      expect(session.options()).toEqual([]);
      session.setCurrentIndex(1);
      expect(session.position()?.pieces).toEqual(move.position.pieces);
      expect(fetch).toHaveBeenCalledTimes(3);
    } finally {
      dispose();
    }
  });
});
