import React, { useEffect } from 'react';
import ReactDOM from 'react-dom/client';
import '../src/styles/fonts.css';
import '../src/index.css';
import { AppProvider, useApp } from '../src/context/AppStore';
import { MediaInfoSheet } from '../src/components/ToolSheets';

/**
 * Dev-only preview of the 媒体信息 sheet with the mock report (open
 * /dev/MediaInfoSheet.preview.html on the Vite dev server).
 * URL params: theme=light|dark, all=1 (expand every section).
 */

const q = new URLSearchParams(location.search);
const theme = q.get('theme') === 'dark' ? 'dark' : 'light';
document.documentElement.setAttribute('data-theme', theme);
document.body.style.background = theme === 'dark' ? '#111214' : '#ececee';

const Open: React.FC = () => {
  const { openMediaInfo } = useApp();
  useEffect(() => {
    openMediaInfo({ title: 'Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos', serverId: 'srv1', path: 'smb://nas/movies/Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos' });
    if (q.get('all') === '1') {
      const id = window.setInterval(() => {
        const b = document.querySelector<HTMLButtonElement>('button[data-expand-all]');
        if (b) {
          b.click();
          window.clearInterval(id);
        }
      }, 100);
    }
  }, [openMediaInfo]);
  return <MediaInfoSheet />;
};

ReactDOM.createRoot(document.getElementById('root')!).render(
  <AppProvider>
    <Open />
  </AppProvider>,
);
