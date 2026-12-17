import { For, Show, createMemo, createUniqueId } from "solid-js";
import ColorSwatch from "../../../app/components/ColorSwatch.tsx";
import {
  sovereignColorById,
  type SovereignColorId,
} from "../../../app/design/color-system.ts";
import type { Piece } from "../../rules/types.ts";
import type { BoardPlayerTelemetry } from "../../session/boardTelemetry.ts";

import "./game-telemetry-strip.css";

export type GameTelemetryStripProps = {
  player: BoardPlayerTelemetry;
  clock?: string;
  active?: boolean;
  ariaLabel?: string;
};

function RegimeSwatch(props: {
  id: SovereignColorId;
  labelPrefix: string;
  compact?: boolean;
}) {
  const spec = () => sovereignColorById[props.id];
  return (
    <ColorSwatch
      color={props.id}
      label={`${props.labelPrefix}: ${spec().label}`}
      class="game-telemetry-strip__regime"
      classList={{ "game-telemetry-strip__regime--compact": props.compact }}
    />
  );
}

const capturePreviewLimit = 3;

function CapturedPiece(props: { piece: Piece }) {
  return (
    <span
      aria-label={`Captured ${props.piece.color} ${props.piece.role}`}
      class={`game-telemetry-strip__captured-piece piece ${props.piece.role} ${props.piece.color}`}
      role="img"
    />
  );
}

function CaptureSummary(props: { pieces: readonly Piece[]; player: string }) {
  const popoverId = createUniqueId();
  const count = () => props.pieces.length;
  const label = () =>
    `${props.player}: ${count()} captured ${count() === 1 ? "piece" : "pieces"}`;

  return (
    <>
      <button
        aria-label={label()}
        class="game-telemetry-strip__capture-toggle"
        popovertarget={popoverId}
        type="button"
      >
        <span aria-hidden="true" class="game-telemetry-strip__capture-preview">
          <For each={props.pieces.slice(0, capturePreviewLimit)}>
            {(piece) => <CapturedPiece piece={piece} />}
          </For>
          <Show
            when={count() > capturePreviewLimit}
            fallback={<span class="game-telemetry-strip__capture-chevron" />}
          >
            <span>+{count() - capturePreviewLimit}</span>
          </Show>
        </span>
      </button>
      <div
        aria-label={`${props.player} captured pieces`}
        class="game-telemetry-strip__capture-list"
        id={popoverId}
        popover="auto"
        role="region"
        tabindex="0"
      >
        <div class="game-telemetry-strip__capture-heading">
          Captures ({count()})
        </div>
        <div class="game-telemetry-strip__capture-pieces">
          <For each={props.pieces}>
            {(piece) => <CapturedPiece piece={piece} />}
          </For>
        </div>
      </div>
    </>
  );
}

export default function GameTelemetryStrip(props: GameTelemetryStripProps) {
  const otherControlledRegimes = createMemo(() =>
    props.player.controlledRegimes.filter(
      (regime) => regime !== props.player.currentRegime,
    ),
  );
  const captures = () => {
    const pieces = props.player.capturedPieces;
    return pieces?.length ? pieces : undefined;
  };
  const capturesUnavailable = () => props.player.capturedPieces === undefined;
  const hasDetails = () =>
    otherControlledRegimes().length > 0 || capturesUnavailable() || captures();

  return (
    <div
      aria-label={
        props.ariaLabel ?? `${props.player.label} board-area telemetry`
      }
      class="game-telemetry-strip"
      classList={{ "game-telemetry-strip--active": props.active }}
    >
      <div class="game-telemetry-strip__layout">
        <div class="game-telemetry-strip__identity">
          <RegimeSwatch
            id={props.player.currentRegime}
            labelPrefix={`${props.player.label} current regime`}
          />
          <span class="game-telemetry-strip__name">{props.player.label}</span>
        </div>
        <Show when={props.clock}>
          <span class="game-telemetry-strip__clock">{props.clock}</span>
        </Show>

        <Show when={hasDetails()}>
          <div class="game-telemetry-strip__details">
            <Show when={otherControlledRegimes().length > 0}>
              <div
                aria-label={`${props.player.label} controlled armies`}
                class="game-telemetry-strip__controlled"
                role="group"
              >
                <For each={otherControlledRegimes()}>
                  {(regime) => (
                    <RegimeSwatch
                      compact
                      id={regime}
                      labelPrefix={`${props.player.label} controls`}
                    />
                  )}
                </For>
              </div>
            </Show>
            <Show when={capturesUnavailable()}>
              <span class="game-telemetry-strip__capture-status">
                Captures unavailable
              </span>
            </Show>
            <Show when={captures()}>
              {(pieces) => (
                <CaptureSummary pieces={pieces()} player={props.player.label} />
              )}
            </Show>
          </div>
        </Show>
      </div>
    </div>
  );
}
