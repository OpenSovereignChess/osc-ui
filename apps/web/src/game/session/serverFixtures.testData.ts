import data from "../../../../server/internal/gameops/testdata/client-bridge.json";
import type { AuthoritativePosition, RoomMove } from "../online/protocol.ts";

// Generated and verified by Go's TestClientBridgeFixtures. JSON imports widen
// string literals; assert the wire types once for all consumer tests.
export const serverFixtures = data as unknown as {
  name: string;
  before: AuthoritativePosition;
  move: RoomMove & { position: AuthoritativePosition };
}[];
