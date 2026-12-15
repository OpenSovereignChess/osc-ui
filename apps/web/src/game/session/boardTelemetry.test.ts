import { expect, test } from "vitest";
import {
  boardTelemetryOrder,
  clockTextForPlayer,
  formatClock,
} from "./boardTelemetry.ts";

test("orders board telemetry by viewer seat", () => {
  expect(boardTelemetryOrder("player1")).toEqual({
    top: "player2",
    bottom: "player1",
  });
  expect(boardTelemetryOrder("player2")).toEqual({
    top: "player1",
    bottom: "player2",
  });
  expect(boardTelemetryOrder("observer")).toEqual({
    top: "player2",
    bottom: "player1",
  });
  expect(boardTelemetryOrder()).toEqual({ top: "player2", bottom: "player1" });
});

test("formats count-up clocks and leaves inactive rows at zero", () => {
  const telemetry = {
    turn: "player1",
    turnStartedAtMonotonicMs: 1_000,
  } as const;

  expect(formatClock(65_400)).toBe("1:05");
  expect(clockTextForPlayer(telemetry, "player1", 66_400)).toBe("1:05");
  expect(clockTextForPlayer(telemetry, "player2", 66_400)).toBe("0:00");
});
