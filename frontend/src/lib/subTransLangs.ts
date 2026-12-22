import { useT, type MessageKey } from '../i18n';

/** The target languages of 字幕翻译 (Go: subtrans.Languages). */
const LANGS: [code: string, label: MessageKey][] = [
  ['zh-CN', 'subTrans.lang.zhCN'],
  ['zh-TW', 'subTrans.lang.zhTW'],
  ['en', 'subTrans.lang.en'],
  ['ja', 'subTrans.lang.ja'],
  ['ko', 'subTrans.lang.ko'],
  ['fr', 'subTrans.lang.fr'],
  ['de', 'subTrans.lang.de'],
  ['es', 'subTrans.lang.es'],
  ['ru', 'subTrans.lang.ru'],
  ['pt', 'subTrans.lang.pt'],
  ['it', 'subTrans.lang.it'],
  ['vi', 'subTrans.lang.vi'],
  ['th', 'subTrans.lang.th'],
];

export function useSubTransLangs(): { value: string; label: string }[] {
  const tr = useT();
  return LANGS.map(([value, label]) => ({ value, label: tr(label) }));
}
