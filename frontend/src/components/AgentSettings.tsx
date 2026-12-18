import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { errorMessage } from '../lib/bridge';
import { agentApi, agentCurlTest, agentPromptEn, agentPromptZh, maskToken, useAgentState, type AgentActivity } from '../lib/agent';
import { useT, type MessageKey } from '../i18n';
import { Badge, Button, IconButton, SettingGroup, SettingRow, Switch, TextField } from './ui/Primitives';
import { Sheet } from './ui/Overlay';
import { copyText } from './ui/ContextMenu';

/* 设置 → AI 接入: the local agent API (internal/service/agent.go): its switch,
   port, token, read-only mode, the prompt to paste into an agent, and the
   recent calls. */

const RESULT_TONE: Record<string, 'ok' | 'warn' | 'err' | 'neutral' | 'accent'> = {
  ok: 'ok',
  confirmed: 'ok',
  needs_confirmation: 'accent',
  cancelled: 'neutral',
  expired: 'neutral',
  read_only: 'warn',
  rate_limited: 'warn',
  confirmation_pending: 'warn',
  denied: 'err',
  error: 'err',
  unknown: 'err',
};

function clock(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

const ActivityRow: React.FC<{ a: AgentActivity; last: boolean }> = ({ a, last }) => {
  const tr = useT();
  const key = `agent.result.${a.result}` as MessageKey;
  const label = tr(key) === key ? a.result : tr(key);
  return (
    <div className={`flex h-10 items-center gap-3 px-4 ${last ? '' : 'hairline-b'}`}>
      <span className="t-xs t-num w-[64px] shrink-0" style={{ color: 'var(--ink-3)' }}>
        {clock(a.at)}
      </span>
      <span className="t-sm t-mono min-w-0 flex-1 truncate" style={{ color: 'var(--ink-1)' }}>
        {a.action}
      </span>
      <Badge tone={RESULT_TONE[a.result] ?? 'neutral'}>{label}</Badge>
    </div>
  );
};

export const AgentSettings: React.FC = () => {
  const tr = useT();
  const { showToast } = useApp();
  const st = useAgentState();
  const [reveal, setReveal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [port, setPort] = useState('');
  const [askReset, setAskReset] = useState(false);
  const [lang, setLang] = useState<'zh' | 'en'>('zh');

  useEffect(() => {
    if (st) setPort(String(st.configPort || 47800));
  }, [st?.configPort]);

  if (!st) return null;
  if (!st.available) {
    return (
      <SettingGroup title={tr('agent.groupApi')}>
        <div className="t-sm px-4 py-4" style={{ color: 'var(--ink-3)' }}>
          {tr('agent.unavailable')}
        </div>
      </SettingGroup>
    );
  }

  const run = async (f: () => Promise<unknown>, done?: string) => {
    setBusy(true);
    try {
      await f();
      if (done) showToast(done);
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const copy = (text: string, done: string) => void copyText(text).then(() => showToast(done));

  const addr = `127.0.0.1:${st.port}`;
  const status = st.listening
    ? st.port !== st.configPort
      ? tr('agent.listeningMoved', { addr, want: st.configPort })
      : tr('agent.listening', { addr })
    : st.enabled && st.error
      ? tr('agent.failed', { error: st.error })
      : tr('agent.off');
  const applyPort = () => {
    const n = Number(port);
    if (!Number.isInteger(n) || n < 1024 || n > 65535) {
      showToast(tr('agent.portInvalid'));
      setPort(String(st.configPort));
      return;
    }
    if (n !== st.configPort) void run(() => agentApi.setPort(n));
  };
  const promptOf = (token: string) => (lang === 'zh' ? agentPromptZh(st.port, token) : agentPromptEn(st.port, token));
  const shownToken = reveal ? st.token : maskToken(st.token);

  return (
    <>
      <SettingGroup title={tr('agent.groupApi')}>
        <SettingRow
          icon="sparkles"
          label={tr('agent.enableLabel')}
          description={status}
          control={<Switch checked={st.enabled} onChange={(on) => void run(() => agentApi.setEnabled(on))} ariaLabel={tr('agent.enableLabel')} />}
        />
        <SettingRow
          icon="network"
          label={tr('agent.portLabel')}
          description={tr('agent.portDesc')}
          control={
            <TextField
              value={port}
              inputMode="numeric"
              mono
              containerClassName="w-[96px]"
              aria-label={tr('agent.portLabel')}
              onChange={(e) => setPort(e.target.value.replace(/\D/g, '').slice(0, 5))}
              onBlur={applyPort}
              onKeyDown={(e) => {
                if (e.key === 'Enter') (e.target as HTMLInputElement).blur();
              }}
            />
          }
        />
        {st.token && (
          <SettingRow
            icon="password"
            label={tr('agent.tokenLabel')}
            description={shownToken}
            control={
              <div className="flex items-center gap-1.5">
                <IconButton icon={reveal ? 'eye-off' : 'eye'} label={reveal ? tr('agent.hide') : tr('agent.show')} size="sm" onClick={() => setReveal((v) => !v)} />
                <IconButton icon="copy" label={tr('agent.copyToken')} size="sm" onClick={() => copy(st.token, tr('agent.tokenCopied'))} />
                <Button size="sm" icon="rotate-cw" disabled={busy} onClick={() => void run(() => agentApi.regenerateToken(), tr('agent.regenerated'))}>
                  {tr('agent.regenerate')}
                </Button>
              </div>
            }
          />
        )}
        <SettingRow
          icon="eye"
          label={tr('agent.readOnlyLabel')}
          description={tr('agent.readOnlyDesc')}
          last
          control={<Switch checked={st.readOnly} onChange={(on) => void run(() => agentApi.setReadOnly(on))} ariaLabel={tr('agent.readOnlyLabel')} />}
        />
      </SettingGroup>

      <SettingGroup title={tr('agent.groupPrompt')}>
        <SettingRow
          icon="clipboard"
          label={tr('agent.promptLabel')}
          description={st.listening ? tr('agent.promptDesc') : tr('agent.offHint')}
          control={
            <Button variant="primary" size="sm" icon="copy" disabled={!st.listening} onClick={() => copy(promptOf(st.token), tr('agent.promptCopied'))}>
              {tr('agent.copyPrompt')}
            </Button>
          }
        />
        <SettingRow
          icon="text-cursor"
          label={tr('agent.curlLabel')}
          description={tr('agent.curlDesc')}
          last={!st.listening}
          control={
            <Button size="sm" icon="copy" disabled={!st.listening} onClick={() => copy(agentCurlTest(st.port, st.token), tr('agent.curlCopied'))}>
              {tr('agent.copyCurl')}
            </Button>
          }
        />
        {st.listening && (
          <div className="space-y-2 px-4 pt-3 pb-4">
            <div className="flex items-center justify-between gap-2">
              <span className="t-xs font-semibold" style={{ color: 'var(--ink-3)' }}>
                {tr('agent.previewTitle')}
              </span>
              <div className="flex items-center gap-1.5">
                <Button size="sm" variant={lang === 'zh' ? 'secondary' : 'ghost'} onClick={() => setLang('zh')}>
                  {tr('agent.langZh')}
                </Button>
                <Button size="sm" variant={lang === 'en' ? 'secondary' : 'ghost'} onClick={() => setLang('en')}>
                  {tr('agent.langEn')}
                </Button>
              </div>
            </div>
            <pre
              className="agent-prompt t-xs t-mono scroll-area max-h-[280px] overflow-auto rounded-[12px] px-3.5 py-3 whitespace-pre-wrap"
              style={{ background: 'var(--bg-sunken)', color: 'var(--ink-2)', userSelect: 'text', margin: 0 }}
              aria-label={tr('agent.previewTitle')}
              tabIndex={0}
            >
              {promptOf(shownToken)}
            </pre>
          </div>
        )}
      </SettingGroup>

      <SettingGroup title={tr('agent.groupActivity')}>
        {st.activity.length === 0 ? (
          <div className="t-sm px-4 py-4" style={{ color: 'var(--ink-3)' }}>
            {tr('agent.activityEmpty')}
          </div>
        ) : (
          <div className="scroll-area max-h-[400px] overflow-auto">
            {st.activity.map((a, i) => (
              <ActivityRow key={`${a.at}-${i}`} a={a} last={i === st.activity.length - 1} />
            ))}
          </div>
        )}
      </SettingGroup>

      <SettingGroup title={tr('settings.reset.group')}>
        <SettingRow
          icon="rotate-cw"
          label={tr('agent.resetLabel')}
          description={tr('agent.resetDesc')}
          last
          control={
            <Button size="sm" onClick={() => setAskReset(true)}>
              {tr('common.restoreDefault')}
            </Button>
          }
        />
      </SettingGroup>
      <Sheet
        open={askReset}
        onClose={() => !busy && setAskReset(false)}
        width={460}
        title={tr('agent.resetConfirmTitle')}
        footer={
          <>
            <span className="flex-1" />
            <Button onClick={() => setAskReset(false)} disabled={busy}>
              {tr('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={busy}
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await agentApi.reset();
                  setAskReset(false);
                  setReveal(false);
                }, tr('agent.resetDone'))
              }
            >
              {tr('common.restoreDefault')}
            </Button>
          </>
        }
      >
        <div className="t-base" style={{ color: 'var(--ink-1)' }}>
          {tr('agent.resetDesc')}
        </div>
      </Sheet>
    </>
  );
};
