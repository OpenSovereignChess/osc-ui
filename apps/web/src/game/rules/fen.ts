import { colors, files, ranks, roles, type Key, type Pieces } from "./types.ts";

const colorCodes = "wasbproygcnv";
const roleCodes = "pnbrqk";

// Static starting-board artwork, also used as the editor's offline canvas.
// User-supplied FEN is always parsed by the server.
const startingPlacement =
  "aqabvrvnbrbnbbbqbkbbbnbrynyrsbsq/aranvpvpbpbpbpbpbpbpbpbpypypsnsr/nbnp12opob/nqnp12opoq/crcp12rprr/cncp12rprn/gbgp12pppb/gqgp12pppq/yqyp12vpvq/ybyp12vpvb/onop12npnn/orop12npnr/rqrp12cpcq/rbrp12cpcb/srsnppppwpwpwpwpwpwpwpwpgpgpanar/sqsbprpnwrwnwbwqwkwbwnwrgngrabaq";

export function startingPieces(): Pieces {
  const pieces: Pieces = new Map();
  startingPlacement.split("/").forEach((row, index) => {
    let file = 0;
    for (const [token] of row.matchAll(/\d+|../g)) {
      if (/^\d/.test(token)) {
        file += Number(token);
      } else {
        pieces.set(`${files[file++]}${ranks[15 - index]}`, {
          color: colors[colorCodes.indexOf(token[0])],
          role: roles[roleCodes.indexOf(token[1])],
        });
      }
    }
  });
  return pieces;
}

// Serialize an editor draft even if it's incomplete. An edited setup cannot
// keep the castling rights of the original arrangement.
export function writeSetup(pieces: Pieces, originalFen?: string): string {
  const rows = [...ranks].reverse().map((rank) => {
    let row = "";
    let empty = 0;
    for (const file of files) {
      const piece = pieces.get(`${file}${rank}` as Key);
      if (!piece) {
        empty++;
        continue;
      }
      if (empty) row += empty;
      empty = 0;
      row +=
        colorCodes[colors.indexOf(piece.color)] +
        roleCodes[roles.indexOf(piece.role)];
    }
    return empty ? row + empty : row;
  });
  const [, turn = "1", first = "w", second = "b", , ply = "0"] =
    originalFen?.split(" ") ?? [];
  return `${rows.join("/")} ${turn} ${first} ${second} - ${ply}`;
}

export function fenFromUrl(): string | undefined {
  return new URL(window.location.href).searchParams.get("fen") ?? undefined;
}

export function positionUrl(pathname: string, fen?: string): string {
  return fen === undefined
    ? pathname
    : `${pathname}?${new URLSearchParams({ fen })}`;
}

export function replaceFenUrl(fen?: string): void {
  window.history.replaceState(
    null,
    "",
    positionUrl(window.location.pathname, fen),
  );
}
