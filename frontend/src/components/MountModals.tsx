import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, isMacOS } from '../lib/bridge';
import { Sheet } from './ui/Overlay';
import { Button, IconButton, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';

interface ModalProps {
  open: boolean;
  onClose: () => void;
}

/** Adds a local folder as a sidebar shortcut (browser preview / manual path). */
export const AddShortcutModal: React.FC<ModalProps> = ({ open, onClose }) => {
  const t = useT();
  const { addShortcut, isDesktop } = useApp();
  const [name, setName] = useState('');
  const [path, setPath] = useState('');

  useEffect(() => {
    if (open) {
      setName('');
      setPath('');
    }
  }, [open]);

  const submit = () => {
    if (!path.trim()) return;
    const parts = path.trim().replace(/[/\\]+$/, '').split(/[/\\]/);
    addShortcut(name.trim() || parts[parts.length - 1] || path.trim(), '本地', path.trim());
    onClose();
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      width={460}
      title={t('mount.title')}
      subtitle={t('mount.subtitle')}
      leading={
        <span className="flex h-10 w-10 items-center justify-center rounded-full" style={{ background: '#f2711c1c', color: '#f2711c' }}>
          <Icon name="folder-plus" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" disabled={!path.trim()} onClick={submit}>
            {t('common.add')}
          </Button>
        </>
      }
    >
      <div className="space-y-3 pt-1">
        <TextField
          label={t('mount.folderPath')}
          mono
          data-autofocus
          value={path}
          placeholder={t(isMacOS() ? 'mount.folderPlaceholderMac' : 'mount.folderPlaceholder')}
          onChange={(e) => setPath(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && submit()}
          trailing={
            isDesktop ? (
              <IconButton
                icon="folder-open"
                label={t('common.browse')}
                size="xs"
                tone="ghost"
                onClick={async () => {
                  const dir = await desktopBridge.pickFolder(t('mount.pickFolder')).catch(() => '');
                  if (dir) setPath(dir);
                }}
              />
            ) : undefined
          }
        />
        <TextField label={t('mount.name')} value={name} placeholder={t('mount.namePlaceholder')} onChange={(e) => setName(e.target.value)} />
      </div>
    </Sheet>
  );
};
