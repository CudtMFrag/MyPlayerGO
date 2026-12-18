import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '../../context/AppStore';
import { errorMessage, isMyGoDesktop } from '../../lib/bridge';
import { getLocale, useT } from '../../i18n';
import { Button, IconButton } from '../ui/Primitives';
import { usePresence } from '../ui/Overlay';
import { Icon } from '../icons/Icon';
import { TicketPass, usePassImages } from './TicketPass';
import { dominantColor, fallbackColor, passHeight, passView, renderPassPNG, PASS_W, STUB_H } from './ticketPaint';
import { call, closeTicketSheet, deleteTicket, nextNo, offerTicket, onTicketOpen, onTicketPrompt, openSavedTicket, openTicketSheet, reloadTickets, requestWallet, saveTicket, ticketsNow, useTicketSheet, useTickets, type DraftSource, type SheetState, type Ticket } from './ticketModel';
import { mockPrompt } from './ticketMock';
import './ticket.css';

/** Resolves once the page is visible and has painted two frames. */
function untilPainting(): Promise<void> {
  return new Promise((resolve) => {
    const frames = () => requestAnimationFrame(() => requestAnimationFrame(() => window.setTimeout(resolve, 120)));
    if (document.visibilityState === 'visible') {
      frames();
      return;
    }
    const on = () => {
      if (document.visibilityState !== 'visible') return;
      document.removeEventListener('visibilitychange', on);
      frames();
    };
    document.addEventListener('visibilitychange', on);
  });
}

/** The pass colours on offer besides the poster's own (自动): a short,
 * Wallet-like set; the ink (white or dark) follows each one. */
// Seven swatches in all with 自动, so the row stays short.
const PASS_COLORS = ['#b23a2f', '#c2662d', '#3f7a4f', '#2f5f9e', '#7a3f8f', '#1c1c1f'];

function reducedMotion(): boolean {
  // The app's own setting, never Windows' animation switch.
  return document.documentElement.getAttribute('data-motion') === 'reduced';
}

/* ---------- Stars ---------- */

const Stars: React.FC<{ value: number; onChange: (v: number) => void }> = ({ value, onChange }) => {
  const tr = useT();
  const [hover, setHover] = useState<number | null>(null);
  const shown = hover ?? value;
  return (
    <div className="tk-stars" role="radiogroup" aria-label={tr('ticket.sheet.rating')} onPointerLeave={() => setHover(null)}>
      {[0, 1, 2, 3, 4].map((i) => {
        const fill = Math.max(0, Math.min(1, shown - i));
        const pick = (e: React.PointerEvent | React.MouseEvent) => {
          const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
          return i + ((e.clientX - r.left) / r.width < 0.5 ? 0.5 : 1);
        };
        return (
          <button
            key={i}
            type="button"
            className="tk-star"
            aria-label={tr('ticket.sheet.starsN', { n: i + 1 })}
            onPointerMove={(e) => setHover(pick(e))}
            onClick={(e) => {
              const v = pick(e);
              onChange(v === value ? 0 : v);
            }}
          >
            <svg viewBox="0 0 24 24" width="26" height="26" aria-hidden>
              <defs>
                <clipPath id={`tk-half-${i}`}>
                  <rect x="0" y="0" width={24 * fill} height="24" />
                </clipPath>
              </defs>
              <path className="tk-star-empty" d="M12 2.6l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.4l-5.9 3.3 1.3-6.6-4.9-4.6 6.6-.8z" />
              <path className="tk-star-full" clipPath={`url(#tk-half-${i})`} d="M12 2.6l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.4l-5.9 3.3 1.3-6.6-4.9-4.6 6.6-.8z" />
            </svg>
          </button>
        );
      })}
      <span className="tk-stars-value t-num">{shown > 0 ? shown.toFixed(1) : ''}</span>
    </div>
  );
};

/* ---------- The stage ---------- */

const Stage: React.FC<{ s: SheetState; closing: boolean; onClose: () => void }> = ({ s, closing, onClose }) => {
  const tr = useT();
  const { showToast, setNav } = useApp();
  const { tickets } = useTickets();
  const [tk, setTk] = useState<Ticket>(s.ticket);
  const [mode, setMode] = useState(s.mode);
  const [tear, setTear] = useState<'attached' | 'tearing' | 'torn'>(s.mode === 'new' ? 'attached' : 'torn');
  const [busy, setBusy] = useState<'' | 'add' | 'copy' | 'export'>('');
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [vh, setVh] = useState(window.innerHeight);
  const images = usePassImages(s.poster, s.logo);
  const reviewRef = useRef<HTMLInputElement | null>(null);

  // The pass colour comes from the poster (once, when the pass is made).
  useEffect(() => {
    if (!images.ready || tk.color) return;
    const c = (images.poster && dominantColor(images.poster)) || fallbackColor(tk.title);
    setTk((x) => ({ ...x, color: c }));
  }, [images.ready, images.poster, tk.color, tk.title]);

  useEffect(() => {
    const onResize = () => setVh(window.innerHeight);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  // 自动: the poster's own colour, first among the swatches.
  const auto = useMemo(() => (images.ready && images.poster && dominantColor(images.poster)) || fallbackColor(tk.title), [images.ready, images.poster, tk.title]);
  const no = tk.no || nextNo(tickets);
  const view = useMemo(() => passView(tk, tickets, no), [tk, tickets, no]);
  const stub = tear !== 'torn';
  // The slot keeps the stub's room after it tears off, so the pass stays put.
  const slotH = passHeight(view) + (s.mode === 'new' ? STUB_H : 0);
  const zoom = Math.min(1, (vh - 56) / slotH);

  const persistEdits = useCallback(async () => {
    if (mode !== 'view' || !dirty || !tk.id) return;
    setDirty(false);
    await saveTicket(tk).catch(() => {});
  }, [mode, dirty, tk]);

  const close = useCallback(() => {
    void persistEdits();
    onClose();
  }, [persistEdits, onClose]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        close();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [close]);

  const edit = (patch: Partial<Ticket>) => {
    setTk((x) => ({ ...x, ...patch }));
    setDirty(true);
  };

  const add = async () => {
    if (busy) return;
    setBusy('add');
    try {
      const saved = await saveTicket({ ...tk, logo: s.logoSrc || s.logo || undefined, review: tk.review?.trim() || undefined, rating: tk.rating || undefined }, s.posterSrc || s.poster);
      setTk(saved);
      setDirty(false);
      setTear('tearing');
      window.setTimeout(() => {
        setTear('torn');
        setMode('view');
      }, reducedMotion() ? 220 : 980);
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy('');
    }
  };

  const png = () => renderPassPNG(view, images, { stub: tear !== 'torn', scale: 3 });
  const fileName = () => `${tr('ticket.fileName', { title: tk.title })} ${view.stubNo.replace('No. ', '')}`;

  const copy = async () => {
    setBusy('copy');
    try {
      await call<void>('TicketCopyPNG', await png());
      showToast(tr('ticket.sheet.copied'));
    } catch {
      showToast(tr('ticket.sheet.copyFailed'));
    } finally {
      setBusy('');
    }
  };

  const exportPng = async () => {
    setBusy('export');
    try {
      const r = await call<{ path?: string; cancelled?: boolean }>('TicketExportPNG', await png(), fileName());
      if (r.path) showToast(tr('ticket.sheet.exported'));
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy('');
    }
  };

  const remove = async () => {
    if (!confirmDelete) {
      setConfirmDelete(true);
      window.setTimeout(() => setConfirmDelete(false), 3200);
      return;
    }
    await deleteTicket(tk.id).catch(() => {});
    showToast(tr('ticket.sheet.deleted'));
    onClose();
  };

  const openWallet = () => {
    close();
    requestWallet();
    setNav('history');
  };

  const date = new Date(tk.startedAt);
  const isNew = mode === 'new';

  return (
    <div className="tk-stage fixed inset-0 z-[210] flex items-center justify-center" data-state={closing ? 'closed' : 'open'} data-auto={s.auto ? 'true' : undefined}>
      <div className="scrim-blur" data-state={closing ? 'closed' : 'open'} onClick={close}>
        <span />
        <span />
        <span />
        <span />
      </div>
      <div className="tk-layout relative flex items-center gap-9">
        <div className="tk-pass-slot" style={{ zoom, width: PASS_W, height: slotH }}>
          <TicketPass view={view} images={images} stub={stub} tear={tear} className="tk-enter" />
        </div>
        <div className="tk-panel" data-mode={mode}>
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <div className="t-xs font-semibold tracking-[0.04em]" style={{ color: 'var(--ink-3)' }}>
                {isNew ? (s.auto ? tr('ticket.sheet.finished') : tr('ticket.sheet.newTitle')) : tr('ticket.sheet.inWallet')}
              </div>
              <div className="t-lg mt-1 truncate font-semibold">
                {tk.title}
              </div>
              <div className="t-xs t-num mt-1" style={{ color: 'var(--ink-3)' }}>
                {date.toLocaleDateString(getLocale(), { year: 'numeric', month: 'long', day: 'numeric' })}
              </div>
            </div>
            <IconButton glyph="x" label={tr('common.close')} kbd="Esc" size="sm" onClick={close} />
          </div>

          <div className="mt-5">
            <div className="field-label">{tr('ticket.sheet.rating')}</div>
            <Stars value={tk.rating ?? 0} onChange={(rating) => edit({ rating })} />
          </div>
          <label className="mt-4 block">
            <span className="field-label">{tr('ticket.sheet.review')}</span>
            <span className="field">
              <input
                ref={reviewRef}
                value={tk.review ?? ''}
                maxLength={140}
                spellCheck={false}
                autoComplete="off"
                placeholder={tr('ticket.sheet.reviewPlaceholder')}
                onChange={(e) => edit({ review: e.target.value })}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && isNew) void add();
                }}
              />
            </span>
          </label>

          <div className="mt-4">
            <div className="field-label">{tr('ticket.sheet.color')}</div>
            <div className="tk-swatches" role="radiogroup" aria-label={tr('ticket.sheet.color')}>
              {(() => {
                const cur = (tk.color || auto).toLowerCase();
                const list = [auto, ...PASS_COLORS.filter((c) => c.toLowerCase() !== auto.toLowerCase())];
                return list.map((c, i) => (
                  <button
                    key={c + i}
                    type="button"
                    role="radio"
                    aria-checked={cur === c.toLowerCase()}
                    className="tk-swatch"
                    data-on={cur === c.toLowerCase() || undefined}
                    data-auto={i === 0 || undefined}
                    style={{ '--sw': c } as React.CSSProperties}
                    data-tip={i === 0 ? tr('ticket.sheet.colorAuto') : undefined}
                    aria-label={i === 0 ? tr('ticket.sheet.colorAuto') : c}
                    onClick={() => edit({ color: c })}
                  />
                ));
              })()}
            </div>
          </div>

          <div className="mt-6 flex items-center gap-2">
            {isNew ? (
              <Button variant="primary" size="lg" icon="ticket" className="flex-1" loading={busy === 'add'} disabled={tear !== 'attached'} onClick={() => void add()}>
                {tr('ticket.sheet.add')}
              </Button>
            ) : (
              <Button variant="primary" size="lg" className="flex-1" onClick={close}>
                {tr('common.done')}
              </Button>
            )}
            <IconButton icon="copy" label={tr('ticket.sheet.copy')} size="lg" disabled={busy !== '' || !images.ready} onClick={() => void copy()} />
            <IconButton icon="download" label={tr('ticket.sheet.export')} size="lg" disabled={busy !== '' || !images.ready} onClick={() => void exportPng()} />
          </div>
          {/* A new pass is let go with the × (no second way out). */}
          {!isNew && (
            <div className="mt-3 flex min-h-[28px] items-center justify-between">
              <button type="button" className="tk-link" onClick={openWallet}>
                <Icon name="ticket" size={14} still />
                {tr('ticket.sheet.openWallet')}
              </button>
              <button type="button" className="tk-link" data-danger="true" data-armed={confirmDelete ? 'true' : undefined} onClick={() => void remove()}>
                {confirmDelete ? tr('ticket.sheet.confirmDelete') : tr('ticket.sheet.delete')}
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};

/**
 * Mounted once in the library window: shows the pass being offered or
 * opened, and offers one when Go says a finished film's player closed.
 */
export const TicketHost: React.FC = () => {
  const sheet = useTicketSheet();
  const { servers, media, gatewayBase } = useApp();
  const { mounted, state } = usePresence(Boolean(sheet), 240);
  const [shown, setShown] = useState<SheetState | null>(sheet);
  useEffect(() => {
    if (sheet) setShown(sheet);
  }, [sheet]);

  const ctx = useRef({ servers, media, gatewayBase });
  ctx.current = { servers, media, gatewayBase };

  useEffect(
    () =>
      onTicketPrompt((p) => {
        // The window was behind the player: start the greeting once it
        // shows and paints, so its entrance plays where it can be seen.
        void untilPainting()
          .then(() => offerTicket(p, ctx.current, { auto: true }))
          .catch(() => {});
      }),
    [],
  );

  // The player's 查看: the pass just made there (the film plays on).
  useEffect(
    () =>
      onTicketOpen((p) => {
        void reloadTickets()
          .then(untilPainting)
          .then(() => {
            const tk = ticketsNow().find((x) => x.id === p.id);
            if (tk) openSavedTicket(tk);
          })
          .catch(() => {});
      }),
    [],
  );

  // The browser preview: ?ticket=new shows the greeting of a film that just ended.
  useEffect(() => {
    if (isMyGoDesktop()) return;
    // ?still=1: every animation at its end (headless screenshots).
    if (new URLSearchParams(window.location.search).get('still') === '1') document.documentElement.classList.add('tk-still');
    const q = new URLSearchParams(window.location.search).get('ticket');
    if (q === 'new' || q === 'manual') {
      const d = mockPrompt();
      openTicketSheet({ mode: 'new', ticket: d.ticket, poster: d.poster, logo: d.logo, auto: q === 'new' });
    } else if (q === 'view') {
      const id = new URLSearchParams(window.location.search).get('tid');
      void import('./ticketModel').then(async (m) => {
        await m.reloadTickets();
        const tk = ticketsNow().find((x) => x.id === id) ?? ticketsNow()[0];
        if (tk) m.openSavedTicket(tk);
      });
    }
  }, []);

  if (!mounted || !shown) return null;
  return createPortal(<Stage key={shown.seq} s={shown} closing={state === 'closed'} onClose={closeTicketSheet} />, document.body);
};

/** Makes a pass from a page (history, a film's page): opens the existing
 * one when this sitting already has a pass. */
export function useMakeTicket(): (src: DraftSource) => void {
  const { servers, media, gatewayBase, showToast } = useApp();
  const tr = useT();
  return (src) =>
    void offerTicket(src, { servers, media, gatewayBase })
      .then((r) => {
        if (r === 'existing') showToast(tr('ticket.already'));
      })
      .catch((e) => showToast(errorMessage(e)));
}

/** Whether a path can have a pass (films and episodes, not music). */
export function ticketable(path: string): boolean {
  return !/\.(mp3|flac|m4a|aac|alac|wav|aiff?|ape|ogg|oga|opus|wma|dsf|dff|wv)$/i.test(path.split('?')[0]);
}
