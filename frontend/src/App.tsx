import React, { Suspense, lazy } from 'react';

// Each window loads only its own code: the library window, or the player
// window and its full-screen overlay.
const MainApp = lazy(() => import('./MainApp'));
const PlayerApp = lazy(() => import('./components/player/PlayerApp').then((m) => ({ default: m.PlayerApp })));

export const App: React.FC = () => {
  const qs = typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : null;
  const mode = qs?.get('mode') ?? null;
  const unified = qs?.get('unified') === '1';
  return (
    <Suspense fallback={null}>
      {mode === 'player' || mode === 'overlay' ? <PlayerApp overlay={mode === 'overlay'} unified={unified} /> : <MainApp />}
    </Suspense>
  );
};

export default App;
