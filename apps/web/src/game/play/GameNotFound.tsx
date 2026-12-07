import Button from "../../app/components/Button.tsx";

export default function GameNotFound(props: { roomCode: string }) {
  const recoveryEmail = () =>
    `mailto:support@playsovereignchess.com?subject=${encodeURIComponent(`Game history request: ${props.roomCode}`)}&body=${encodeURIComponent(`Hi,\n\nI'd like a copy of my game history for room ${props.roomCode}.\n\nThank you!`)}`;

  return (
    <div class="play-not-found" role="status">
      <p class="eyebrow">404</p>
      <h1>Game not found</h1>
      <p>This game doesn’t exist, or the room code is invalid.</p>
      {/* Temporary rollout notice: remove after the legacy recovery period. */}
      <aside
        class="play-migration-notice"
        aria-labelledby="migration-notice-title"
      >
        <h2 id="migration-notice-title">Missing an older game?</h2>
        <p>
          Our rules update required removing some older games.{" "}
          <a href={recoveryEmail()}>Request a copy of your game history.</a>
        </p>
      </aside>
      <Button variant="primary" href="/play">
        Back to play
      </Button>
    </div>
  );
}
