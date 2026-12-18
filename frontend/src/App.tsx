import React, { Suspense, lazy } from 'react';

// Each window loads only its own code: the library window, or the player
// window and its full-screen overlay.
const MainApp = lazy(() => import('./MainApp'));
const PlayerApp = lazy(() => import('./components/player/PlayerApp').then((m) => ({ default: m.PlayerApp })));

export const App: React.FC = () => {
  const mode = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('mode') : null;
  return (
    <Suspense fallback={null}>
      {mode === 'player' || mode === 'overlay' ? <PlayerApp overlay={mode === 'overlay'} /> : <MainApp />}
    </Suspense>
  );
};

export default App;
