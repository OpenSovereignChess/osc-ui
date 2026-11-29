// Run from the repository root:
// node --experimental-transform-types apps/server/internal/rules/testdata/generate-reference.mjs
// This is a migration oracle, not production code. Go tests use its checked-in
// output and need neither Node nor the TypeScript workspace installed.
import { writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { SovereignChess, Setup, initialFEN, normalMove, moveNotation } from '../../../../../packages/rules/src/index.ts';

const roleIDs = { knight: 2, bishop: 3, rook: 4, queen: 5, king: 6 };
const colorIDs = { white: 1, ash: 2, slate: 3, black: 4, pink: 5, red: 6, orange: 7, yellow: 8, green: 9, cyan: 10, navy: 11, violet: 12 };
function moves(p) {
  const out = [];
  for (const [from, dests] of p.legalMoves) {
    for (const to of dests.squares()) {
      const promotion = p.board.pieceAt(from)?.role === 'pawn' && (to & 15) >= 6 && (to & 15) <= 9 && (to >> 4) >= 6 && (to >> 4) <= 9;
      for (const role of promotion ? Object.keys(roleIDs) : [undefined]) {
        const m = normalMove(from, to, role);
        if (p.isLegal(m)) out.push({ from, to, promotion: role ? roleIDs[role] : 0 });
      }
    }
  }
  return out.sort((a,b) => a.from-b.from || a.to-b.to || a.promotion-b.promotion);
}
function fixture(name, p) {
  const legal = moves(p);
  // Pick a non-castling normal move: TS notation conflates adjacent king
  // moves and castles while Go actions deliberately distinguish them.
  const sample = legal.find(m => !p.isLegalCastle(normalMove(m.from,m.to))) ?? legal[0];
  const role = Object.keys(roleIDs).find(r => roleIDs[r] === sample.promotion);
  const m = normalMove(sample.from,sample.to,role);
  const next = p.play(m);
  return { name, fen: p.fen, legal, sample, result: { board: next.board.fen, turn: next.turn === 'player1' ? 0 : 1, owned: [colorIDs[next.ownedColorOf('player1')], colorIDs[next.ownedColorOf('player2')]], ply: next.ply, check: next.isCheck, notation: moveNotation(p,m) } };
}
const fixtures = [];
let p = SovereignChess.fromSetup(Setup.parseFen(initialFEN));
for (let i=0; i<16; i++) {
  fixtures.push(fixture(`opening-${i}`,p));
  const legal = moves(p);
  const selected = legal[(i*19+7)%legal.length];
  p = p.play(normalMove(selected.from,selected.to,Object.keys(roleIDs).find(r=>roleIDs[r]===selected.promotion)));
}
for (const [name, fen] of [
 ['king-step','8bk7/16/16/16/16/16/16/16/16/16/16/16/16/16/1wk14/16 1 w b - 0'],
 ['pinned-queen','8bk7/16/16/16/16/16/16/16/16/16/16/16/16/16/16/br3wq3wk7 1 w b - 0'],
 ['capture-controller','8bk7/16/6rq9/16/16/16/16/16/16/12bn3/16/11wp4/16/16/16/8wk7 2 w b - 0'],
 ['chain-control','8bk7/16/5wq10/16/11bp4/5np4yp5/16/16/16/16/7gp8/16/16/16/16/8wk1vq5 1 w b - 0'],
 ['promotion','8bk7/16/16/16/16/16/16/16/16/16/7wp8/16/16/16/16/8wk7 1 w b - 0'],
]) fixtures.push(fixture(name,SovereignChess.fromSetup(Setup.parseFen(fen))));
// The TS directional pin filter incorrectly drops captures of the pinner and
// interpositions toward it. These explicit specification-based differences are
// checked, not silently excluded from the differential assertion.
fixtures.find(f => f.name === 'pinned-queen').intentionalGoOnly = [0,1,2,3].map(to => ({from:4,to,promotion:0}));
writeFileSync(fileURLToPath(new URL('typescript-reference.json',import.meta.url)),JSON.stringify(fixtures,null,2)+'\n');
console.log(`Wrote ${fixtures.length} TypeScript differential fixtures`);
