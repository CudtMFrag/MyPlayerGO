import React from 'react';
import { Icon, type IconName } from './icons/Icon';
import type { MediaItem } from '../types/app';

interface PosterArtProps {
  media: MediaItem;
  aspect?: 'poster' | 'wide';
  className?: string;
  /** Leave out the title (when the card draws its own). */
  bare?: boolean;
}

/** What a file is, for its placeholder: a video, a sound or a picture. */
export type ArtKind = 'video' | 'audio' | 'image';

const AUDIO = /\.(mp3|flac|m4a|aac|wav|ogg|oga|opus|ape|wv|alac|aiff?|dsf|dff|wma|mka)$/i;
const IMAGE = /\.(jpe?g|png|webp|gif|bmp|tiff?|heic|heif|avif|jxl)$/i;

export function artKindOf(m: Pick<MediaItem, 'path' | 'container'> & { title?: string }): ArtKind {
  const p = `${m.path || ''}`.split('?')[0];
  if (AUDIO.test(p) || /^(MP3|FLAC|M4A|AAC|WAV|OGG|OPUS|APE)$/i.test(m.container || '')) return 'audio';
  if (IMAGE.test(p) || /^(JPG|JPEG|PNG|WEBP|GIF|HEIC)$/i.test(m.container || '')) return 'image';
  return 'video';
}

const ICONS: Record<ArtKind, IconName> = { video: 'film', audio: 'music', image: 'image' };

/**
 * The artwork of a file without any: one quiet colour and the mark of what
 * it is (a video, a sound, a picture); the card names it below. Real
 * artwork (server posters, local posters, frame grabs) always comes first.
 */
export const PosterArt: React.FC<PosterArtProps> = ({ media, aspect = 'poster', className = '' }) => {
  const kind = artKindOf(media);
  const wide = aspect === 'wide';
  return (
    <div className={`poster-art relative flex h-full w-full flex-col items-center justify-center overflow-hidden ${className}`} data-kind={kind} data-wide={wide || undefined} aria-hidden="true">
      <span className="poster-mark">
        <Icon name={ICONS[kind]} size={wide ? 30 : 34} still />
      </span>
    </div>
  );
};
