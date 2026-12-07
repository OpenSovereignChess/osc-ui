import { renderToString } from "solid-js/web";
import { expect, test } from "vitest";
import GameNotFound from "./GameNotFound.tsx";

test("missing game shows a 404, recovery notice and a way back, not a join button", () => {
  const html = renderToString(() => <GameNotFound roomCode="ABCD1234" />)
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/\s+/g, " ");
  expect(html).toContain("404");
  expect(html).toContain("Game not found");
  expect(html).toContain("room code is invalid");
  expect(html).toContain('class="play-migration-notice"');
  expect(html).toContain("Missing an older game?");
  expect(html).toContain(
    "Our rules update required removing some older games.",
  );
  expect(html).toContain("Request a copy of your game history.");
  expect(html).toContain('href="/play"');
  expect(html).not.toContain("Join game");
});

for (const roomCode of ["ABCD1234", "ROOM&?#CODE"]) {
  test(`recovery email prefills the subject and room code safely: ${roomCode}`, () => {
    const html = renderToString(() => <GameNotFound roomCode={roomCode} />);
    const href = html.match(/href="(mailto:[^"]+)"/)?.[1];
    expect(href).toBeDefined();
    const email = new URL(href!.replace(/&amp;/g, "&"));
    expect(email.protocol).toBe("mailto:");
    expect(email.pathname).toBe("support@playsovereignchess.com");
    expect(email.searchParams.get("subject")).toBe(
      `Game history request: ${roomCode}`,
    );
    expect(email.searchParams.get("body")).toBe(
      `Hi,\n\nI'd like a copy of my game history for room ${roomCode}.\n\nThank you!`,
    );
    expect([...email.searchParams.keys()]).toEqual(["subject", "body"]);
    expect(email.hash).toBe("");
  });
}
