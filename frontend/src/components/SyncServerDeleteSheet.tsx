import React from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { Sheet } from './ui/Overlay';
import { Button } from './ui/Primitives';

/** 移除 the server that holds the account's sync file: says what that does, then removes it. */
export const SyncServerDeleteSheet: React.FC = () => {
  const t = useT();
  const { syncServerDelete, setSyncServerDelete, deleteServer } = useApp();
  const close = () => setSyncServerDelete(null);
  return (
    <Sheet
      open={Boolean(syncServerDelete)}
      onClose={close}
      width={440}
      title={t('account.syncServerDeleteTitle')}
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button variant="danger" onClick={() => syncServerDelete && deleteServer(syncServerDelete.id, true)}>
            {t('account.syncServerDeleteBtn')}
          </Button>
        </>
      }
    >
      <div className="t-sm pt-1" style={{ color: 'var(--ink-2)' }}>
        {t('account.syncServerDeleteDesc', { name: syncServerDelete?.name ?? '' })}
      </div>
    </Sheet>
  );
};
