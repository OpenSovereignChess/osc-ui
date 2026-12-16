import { renderToString } from "solid-js/web";
import { expect, test } from "vitest";
import type {
  ActiveGameSummary,
  CompletedGameSummary,
} from "../../game/online/protocol.ts";
import type { GamesState } from "../profile/games.ts";
import HomeGames, { HomeGamesView } from "./HomeGames.tsx";

const time = "2026-01-02T12:00:00Z";
const active: ActiveGameSummary = {
  roomCode: "ACTIVE1",
  yourSeat: "player1",
  turn: "player1",
  claimedSeats: 2,
  seq: 1,
  createdAt: time,
  updatedAt: time,
};
const completed: CompletedGameSummary = {
  roomCode: "DONE1",
  yourSeat: "player1",
  updatedAt: time,
  result: { reason: "checkmate", winner: "player1", completedAt: time },
};

function render(state: Partial<GamesState>) {
  return renderToString(() => (
    <HomeGamesView
      state={{ loading: false, refreshedAt: Date.parse(time), ...state }}
    />
  ));
}

test("keeps the preview out of the page until there are games to show", () => {
  expect(renderToString(() => <HomeGames />)).not.toContain("Your games");
  expect(render({ error: "Could not load your games." })).not.toContain(
    "Your games",
  );
  expect(render({ games: [], completedGames: [] })).not.toContain("Your games");
});

test("shows only populated groups", () => {
  const activeOnly = render({ games: [active], completedGames: [] });
  expect(activeOnly).toContain("Active games");
  expect(activeOnly).not.toContain("Completed games");

  const completedOnly = render({ games: [], completedGames: [completed] });
  expect(completedOnly).toContain("Completed games");
  expect(completedOnly).not.toContain("Active games");
});

test("links to the first three active games, first two completed games, and Profile", () => {
  const html = render({
    games: ["ACTIVE1", "ACTIVE2", "ACTIVE3", "ACTIVE4"].map((roomCode) => ({
      ...active,
      roomCode,
    })),
    completedGames: ["DONE1", "DONE2", "DONE3"].map((roomCode) => ({
      ...completed,
      roomCode,
    })),
  });

  expect(html.match(/href="\/play\?room=[^"]+"/g)).toEqual([
    'href="/play?room=ACTIVE1"',
    'href="/play?room=ACTIVE2"',
    'href="/play?room=ACTIVE3"',
    'href="/play?room=DONE1"',
    'href="/play?room=DONE2"',
  ]);
  expect(html).toContain("Your turn");
  expect(html).toContain("You won by checkmate");
  expect(html).toContain('href="/profile"');
  expect(html).toContain("View all games on Profile");
});
