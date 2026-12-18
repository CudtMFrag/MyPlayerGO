import React from 'react';
import { useApp } from '../../context/AppStore';
import { useT } from '../../i18n';
import { SettingGroup, SettingRow, Switch } from '../ui/Primitives';

/** 设置 → 播放 → 片头片尾: what the player does at an episode's intro and
 * credits (films never show any of it). */
export const SkipSettings: React.FC = () => {
  const tr = useT();
  const { settings, updateSettings } = useApp();
  return (
    <SettingGroup title={tr('skip.settings.group')}>
      <SettingRow
        icon="skip-forward"
        label={tr('skip.settings.autoIntro')}
        description={tr('skip.settings.autoDesc')}
        control={<Switch checked={Boolean(settings.skipAutoIntro)} onChange={(skipAutoIntro) => updateSettings({ skipAutoIntro })} ariaLabel={tr('skip.settings.autoIntro')} />}
      />
      <SettingRow
        icon="skip-forward"
        label={tr('skip.settings.autoOutro')}
        description={tr('skip.settings.autoDesc')}
        control={<Switch checked={Boolean(settings.skipAutoOutro)} onChange={(skipAutoOutro) => updateSettings({ skipAutoOutro })} ariaLabel={tr('skip.settings.autoOutro')} />}
      />
      <SettingRow
        icon="playlist"
        label={tr('skip.settings.next')}
        description={tr('skip.settings.nextDesc')}
        last
        control={<Switch checked={Boolean(settings.skipNext)} onChange={(skipNext) => updateSettings({ skipNext })} ariaLabel={tr('skip.settings.next')} />}
      />
    </SettingGroup>
  );
};
