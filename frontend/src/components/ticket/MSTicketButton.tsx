import React from 'react';
import { useApp } from '../../context/AppStore';
import { useT } from '../../i18n';
import { IconButton } from '../ui/Primitives';
import { useMakeTicket } from './TicketSheet';
import { sourceFromHistory } from './ticketModel';
import type { MSItem } from '../../types/app';

/** 生成观影票根 on a Jellyfin/Emby film's or episode's page: its last sitting
 * in the history, else now. */
export const MSTicketButton: React.FC<{ item: MSItem }> = ({ item }) => {
  const tr = useT();
  const { history } = useApp();
  const make = useMakeTicket();
  const onClick = () => {
    const h = history.find((x) => x.remoteId === item.id && x.serverId === item.serverId);
    if (h) return make(sourceFromHistory(h, item.media ?? undefined));
    const now = Date.now();
    const dur = item.runtimeSec ?? item.media?.durationSec ?? 0;
    make({
      mediaId: item.media?.id ?? item.id,
      path: item.media?.path ?? '',
      serverId: item.serverId,
      remoteId: item.id,
      title: item.name,
      startedAt: now - dur * 1000,
      endedAt: now,
      durationSec: dur,
    });
  };
  return <IconButton icon="ticket" label={tr('ticket.make')} size="lg" className="detail-glass" onClick={onClick} />;
};
