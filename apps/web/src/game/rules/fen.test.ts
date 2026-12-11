import { expect, test } from "vitest";
import { serverFixtures } from "../session/serverFixtures.testData.ts";
import { startingPieces, writeSetup } from "./fen.ts";

test("static starting artwork matches the Go starting snapshot", () => {
  const { before } = serverFixtures[0];
  expect(Object.fromEntries(startingPieces())).toEqual(before.pieces);
  expect(writeSetup(startingPieces()).split(" ")[0]).toBe(
    before.fen.split(" ")[0],
  );
});

test("editor exports incomplete drafts and clears rights when exporting an edited setup", () => {
  const draft = new Map([["p16", { color: "navy", role: "queen" }]] as const);
  expect(writeSetup(draft, "unused 2 n b CELNceln 42")).toBe(
    `15nq${"/16".repeat(15)} 2 n b - 42`,
  );
});
