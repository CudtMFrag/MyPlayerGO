import React from 'react';
import { useApp } from '../context/AppStore';
import { EmptyState } from '../components/ui/Primitives';
import { PosterCard } from '../components/MediaCard';
import { INITIAL_MEDIA } from '../data/mockData';
import { useT } from '../i18n';

export const FavoritesView: React.FC = () => {
  const tr = useT();
  const { favoriteIds, media } = useApp();
  const items = [...favoriteIds]
    .map((id) => media.find((m) => m.id === id) ?? INITIAL_MEDIA.find((m) => m.id === id))
    .filter((m): m is NonNullable<typeof m> => Boolean(m));

  if (items.length === 0) {
    return <EmptyState icon="heart" title={tr('favorites.emptyTitle')} description={tr('favorites.emptyDesc')} />;
  }
  return (
    <div className="px-6 pt-2 pb-12">
      <div className="t-xs t-num mb-4" style={{ color: 'var(--ink-3)' }}>
        {tr('favorites.count', { count: items.length })}
      </div>
      <div className="grid gap-x-4 gap-y-7" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }}>
        {items.map((m, i) => (
          <PosterCard key={m.id} item={m} index={i} />
        ))}
      </div>
    </div>
  );
};
