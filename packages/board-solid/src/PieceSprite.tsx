import { createMemo } from "solid-js";
import { BOARD_SIZE, key2pos, posToTranslate } from "@osc/board-core";
import type {
  BoardKey,
  BoardOrientation,
  BoardPiece,
  NumberPair,
} from "@osc/board-core";

import "./styles/piece.generated.css";
import "./styles/piece.css";

type PieceSpriteProps = {
  bounds?: DOMRectReadOnly;
  dragPosition?: NumberPair;
  dragging?: boolean;
  inCheck?: boolean;
  key: BoardKey;
  orientation: BoardOrientation;
  piece: BoardPiece;
};

export default function PieceSprite(props: PieceSpriteProps) {
  const offset = createMemo<NumberPair | null>(() => {
    if (!props.bounds) {
      return null;
    }

    if (props.dragPosition) {
      return [
        props.dragPosition[0] -
          props.bounds.left -
          props.bounds.width / BOARD_SIZE / 2,
        props.dragPosition[1] -
          props.bounds.top -
          props.bounds.height / BOARD_SIZE / 2,
      ];
    }

    const pos = key2pos(props.key);
    const translate = posToTranslate(props.bounds);
    return translate(pos, props.orientation);
  });

  return (
    <div
      class={`piece text-xs ${props.piece.role} ${props.piece.color}${
        props.dragging ? " dragging" : ""
      }${props.inCheck ? " in-check" : ""}`}
      style={{
        transform: offset()
          ? `translate(${offset()![0]}px, ${offset()![1]}px)`
          : undefined,
      }}
    />
  );
}
