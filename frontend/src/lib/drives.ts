import { getLocale, t, type MessageKey } from '../i18n';
import type { DriveField } from '../types/app';
import quarkLogo from '../assets/drives/quark.webp';
import logo115 from '../assets/drives/115.webp';
import baiduLogo from '../assets/drives/baidu.webp';
import aliyunLogo from '../assets/drives/aliyun.webp';
import tianyiLogo from '../assets/drives/tianyi.webp';
import pan123Logo from '../assets/drives/pan123.webp';
import ucLogo from '../assets/drives/uc.webp';

/*
 * Cloud drives (网盘 extension) as people see them. To the rest of the app a
 * drive is a WebDAV server at an address of the app's own making (Go:
 * package drives), and that address names its kind: one of DRIVES, which
 * have a sign-in of their own, or any other drive OpenList knows.
 */

export interface DriveMeta {
  id: string;
  label: string;
  /** Its own logo, else a word of its name for the round mark. */
  logo?: string;
  mark: string;
  hue: string;
  /** How it is signed in to: a QR code, a page of the drive's, or typed in. */
  how: 'qr' | 'page' | 'form';
  /** Its app, which scans the code. */
  app?: string;
  /** The drive's page has other ways to sign in. */
  otherWays?: boolean;
  /** The authorization goes through the OpenList team's server. */
  viaOpenList?: boolean;
}

const kind = (id: string, mark: string, hue: string, how: DriveMeta['how'], more: Partial<DriveMeta> = {}): DriveMeta => ({
  id,
  get label() { return t(`drives.names.${id}` as MessageKey); },
  mark,
  hue,
  how,
  get app() { return how === 'qr' ? t(`drives.apps.${id}` as MessageKey) : undefined; },
  ...more,
});

/** The drives with a sign-in of their own (Go: drives.Kinds). */
export const DRIVES: DriveMeta[] = [
  kind('quark', '夸', '#1f6bff', 'qr', { otherWays: true, logo: quarkLogo }),
  kind('115', '115', '#0c8ce9', 'qr', { logo: logo115 }),
  kind('baidu', '百', '#2f54eb', 'page', { viaOpenList: true, logo: baiduLogo }),
  kind('aliyun', '阿', '#6366f1', 'qr', { viaOpenList: true, logo: aliyunLogo }),
  kind('tianyi', '天', '#e0452f', 'qr', { logo: tianyiLogo }),
  kind('pan123', '123', '#3b82f6', 'form', { logo: pan123Logo }),
  kind('uc', 'UC', '#f07b16', 'qr', { otherWays: true, logo: ucLogo }),
];

/** Names of the other drives, by the kind in their address; the common ones first. Any not here shows OpenList's name. */
const OTHERS: Record<string, [zh: string, en: string]> = {
  onedrive: ['OneDrive', 'OneDrive'],
  googledrive: ['Google Drive', 'Google Drive'],
  dropbox: ['Dropbox', 'Dropbox'],
  '139yun': ['移动云盘', 'China Mobile Cloud'],
  wopan: ['联通云盘', 'China Unicom Cloud'],
  thunder: ['迅雷云盘', 'Thunder'],
  pikpak: ['PikPak', 'PikPak'],
  weiyun: ['腾讯微云', 'Weiyun'],
  guangyapan: ['光鸭云盘', 'Guangya Pan'],
  meganz: ['MEGA', 'MEGA'],
  terabox: ['TeraBox', 'TeraBox'],
  yandexdisk: ['Yandex Disk', 'Yandex Disk'],
  protondrive: ['Proton Drive', 'Proton Drive'],
  seafile: ['Seafile', 'Seafile'],
  cloudrevev4: ['Cloudreve V4', 'Cloudreve V4'],
  cloudreve: ['Cloudreve V3', 'Cloudreve V3'],
  ilanzou: ['蓝奏云优享版', 'iLanzou'],
  feijipan: ['小飞机网盘', 'Feijipan'],
  ctfile: ['城通网盘', 'CTFile'],
  kodbox: ['可道云', 'KodBox'],
  thunderbrowser: ['迅雷浏览器', 'Thunder Browser'],
  thunderx: ['迅雷国际版', 'Thunder X'],
  doubao: ['豆包', 'Doubao'],
  doubaonew: ['豆包（新）', 'Doubao (New)'],
  alidoc: ['钉钉文档', 'DingTalk Docs'],
  wps: ['WPS 云文档', 'WPS'],
  chaoxinggroupdrive: ['超星小组网盘', 'Chaoxing'],
  mopan: ['魔盘', 'MoPan'],
  s3: ['S3 对象存储', 'S3'],
  uss: ['又拍云', 'UPYUN'],
  doge: ['多吉云', 'DogeCloud'],
};
const ORDER = Object.keys(OTHERS);

const DRIVE_HOST = /^([a-z0-9]+)-[a-z0-9]+\.drive\.invalid$/i;

/** The kind of cloud drive a server is, null for any other server. */
export function driveKind(s?: { host?: string } | null): string | null {
  return s?.host?.match(DRIVE_HOST)?.[1].toLowerCase() ?? null;
}

/** A drive's name and look; name is OpenList's, for one not known here. */
export function driveMeta(id: string, name?: string): DriveMeta {
  const own = DRIVES.find((d) => d.id === id);
  if (own) return own;
  const known = OTHERS[id];
  const label = known ? known[getLocale() === 'zh-CN' ? 0 : 1] : name || id.charAt(0).toUpperCase() + id.slice(1);
  return { id, label, mark: label.match(/[\u4e00-\u9fff]/)?.[0] ?? label.slice(0, 1).toUpperCase(), hue: '#64748b', how: 'form' };
}

/** A name inside a Chinese sentence: 登录 115 网盘, but 登录夸克网盘. */
export function inSentence(name: string): string {
  return getLocale() === 'zh-CN' && /^[\x21-\x7e]/.test(name) ? ` ${name}` : name;
}

/** The common ones first, then by name. */
export function byDrive(a: { kind: string }, b: { kind: string }): number {
  const at = (k: string) => (ORDER.includes(k) ? ORDER.indexOf(k) : ORDER.length);
  return at(a.kind) - at(b.kind) || a.kind.localeCompare(b.kind);
}

const FIELDS: Record<string, MessageKey> = {
  username: 'drives.fields.username',
  password: 'drives.fields.password',
  email: 'drives.fields.email',
  phone_number: 'drives.fields.phone',
  address: 'drives.fields.address',
  refresh_token: 'drives.fields.refreshToken',
  access_token: 'drives.fields.accessToken',
  sms_code: 'drives.fields.smsCode',
  verify_code: 'drives.fields.smsCode',
  send_code: 'drives.fields.sendCode',
  two_fa_code: 'drives.fields.twoFactor',
  safe_password: 'drives.fields.safePassword',
  region: 'drives.fields.region',
  root_folder_id: 'drives.fields.rootId',
  root_folder_path: 'drives.fields.rootPath',
  root_path: 'drives.fields.rootPath',
  device_id: 'drives.fields.deviceId',
};

/** What a field is called: ours for the common ones, else OpenList's name made readable. */
export function fieldLabel(f: DriveField): string {
  const key = FIELDS[f.name];
  if (key) return t(key);
  const s = f.name.replace(/_/g, ' ').trim();
  return s.charAt(0).toUpperCase() + s.slice(1);
}

export const isSecretField = (f: DriveField) => /password|token|secret|cookie|authorization|private|_key$/i.test(f.name);