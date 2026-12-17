import { type Setter, createMemo } from "solid-js";
import { BoardView } from "@osc/board-solid";
import type { BoardActions } from "../../input/board.ts";
import type { GameSnapshot } from "../../session/types.ts";
import type { State } from "../../state/state.ts";
import type * as types from "../../rules/types.ts";

type BoardProps = {
  bounds?: DOMRectReadOnly;
  ref?: Setter<HTMLElement | undefined>;
  state: State;
  board: BoardActions;
  snapshot: GameSnapshot;
  onMovePiece: (orig: types.Key, dest: types.Key) => void;
  onDropPiece?: (key: types.Key) => void;
};

export default function Board(props: BoardProps) {
  const dropMode = () => props.state.interaction.dropmode.active;
  const moveHintKeys = createMemo(() => {
    const selected = props.snapshot.selected;
    if (!selected) {
      return [];
    }
    return props.state.position.movable.dests?.get(selected) ?? [];
  });

  return (
    <BoardView
      boardRef={props.ref}
      bounds={props.bounds}
      canDragPiece={(key) =>
        !dropMode() &&
        props.state.interaction.draggable.enabled &&
        props.board.canSelect(props.state, key as types.Key)
      }
      canMove={(orig, dest) =>
        !dropMode() &&
        props.board.canMove(props.state, orig as types.Key, dest as types.Key)
      }
      checkedKey={props.snapshot.checkedKey}
      fallback={<div>Loading...</div>}
      lastMoveKeys={props.snapshot.lastMoveKeys}
      moveHintKeys={moveHintKeys()}
      onCancelDrag={() => {
        props.board.cancelDrag();
      }}
      onMovePiece={(orig, dest) => {
        props.onMovePiece(orig as types.Key, dest as types.Key);
      }}
      onSelectSquare={(key) => {
        if (dropMode()) {
          props.onDropPiece?.(key as types.Key);
          return;
        }
        const selected = props.state.interaction.selected;
        if (
          selected &&
          selected !== key &&
          props.board.canMove(props.state, selected, key as types.Key)
        ) {
          props.onMovePiece(selected, key as types.Key);
          return;
        }
        props.board.selectSquare(props.state, key as types.Key);
      }}
      orientation={props.snapshot.orientation}
      pieces={props.snapshot.pieces}
      selectedKey={props.snapshot.selected}
      viewOnly={props.state.interaction.viewOnly}
    />
  );
}
