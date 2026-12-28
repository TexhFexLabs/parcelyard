import { Injectable } from '@angular/core';

export type Platform = '' | 'mac' | 'windows' | 'linux' | 'android' | 'ios';
export type PreviewKind = '' | 'image' | 'video' | 'audio' | 'pdf' | 'text';

/** Where a file is kept: only on the server, also in R2, or by rule. Empty: like the share or the default. */
export type Choice = '' | 'server' | 'r2' | 'auto';
export interface Place {
  choice: Choice;
  effective: Choice;
  state: 'server' | 'waiting' | 'copying' | 'ready' | 'removing';
  percent: number;
  reason: string;
}

export interface Folder {
  id: string;
  parentId: string | null;
  name: string;
  createdAt: number;
  items: number;
}
export interface StoredFile {
  id: string;
  folderId: string | null;
  name: string;
  size: number;
  sha256: string;
  createdAt: number;
  shares: number;
  preview: PreviewKind;
  platform: Platform;
  storage: Place;
  /** Name of the disk. */
  volume: string;
  move?: { target: string; percent: number; error: '' | 'error' | 'no_space' | 'checksum' };
  /** There may be a small picture. */
  thumb: boolean;
  /** Ids of its tags. */
  tags?: string[];
  /** The folders above it, only in search results. */
  path?: Step[];
}
export interface Step {
  id: string;
  name: string;
}
export interface FoundFolder extends Folder {
  path: Step[];
}
export interface Found {
  files: StoredFile[];
  folders: FoundFolder[];
  total: number;
}
export type TagColor = 'grey' | 'red' | 'amber' | 'green' | 'teal' | 'blue' | 'violet' | 'pink';
export interface Tag {
  id: string;
  name: string;
  color: TagColor;
  files: number;
}
export interface Branch {
  id: string;
  parentId: string | null;
  name: string;
  /** Number of folders directly below. */
  folders: number;
}
export interface FileShare {
  id: string;
  name: string;
  version: string;
}
export interface Volume {
  name: string;
  free: number;
  total: number;
  used: number;
  default: boolean;
  error: boolean;
}
export interface Trashed {
  id: string;
  batch: string;
  path: string[];
  name: string;
  size: number;
  deletedAt: number;
}
export interface Earlier {
  id: string;
  size: number;
  sha256: string;
  createdAt: number;
  replacedAt: number;
}
export interface Listing {
  /** Ids of those in it that others on this server may look at. */
  given?: string[];
  path: Folder[];
  folders: Folder[];
  files: StoredFile[];
}
export interface ServerUpload {
  id: string;
  folderId: string | null;
  name: string;
  size: number;
  chunkSize: number;
  modified: number;
  state: 'open' | 'finishing' | 'done' | 'failed';
  parts: { index: number; sha256: string }[];
}
export type ShareStatus = 'open' | 'locked' | 'expired' | 'exhausted';
export interface ShareItem {
  id: string;
  fileId: string;
  platform: Platform;
  name: string;
  size: number;
  sha256: string;
  storage: Place;
}
export interface ShareVersion {
  id: string;
  label: string;
  notes: string;
  createdAt: number;
  items: ShareItem[];
}
export interface Share {
  id: string;
  slug: string;
  url: string;
  name: string;
  description: string;
  cover: string;
  hasPassword: boolean;
  expiresAt: number | null;
  maxDownloads: number | null;
  downloadCount: number;
  locked: boolean;
  storage: Choice;
  createdAt: number;
  updatedAt: number;
  status: ShareStatus;
  versionCount: number;
  latest: string;
  totalSize: number;
  versions?: ShareVersion[];
  kind: ShareKind;
  folderId: string | null;
  /** Names of the folders down to the shared one. */
  folderPath?: string[];
  fileCount: number;
  accent: string;
  text: string;
  maxFile: number;
  maxTotal: number;
  maxFiles: number;
  received?: { files: number; bytes: number; open: number };
  /** The last 30 days, downloads per day. Only in the list, and missing if nothing happened. */
  recent?: Sums & { days: number[] };
  /** The first one has the id of the share and is always there. */
  links: ShareLink[];
}
/** Chosen files in versions, a whole folder, or a request for files. */
export type ShareKind = 'files' | 'folder' | 'request';
export interface ShareLink {
  id: string;
  slug: string;
  url: string;
  name: string;
  hasPassword: boolean;
  expiresAt: number | null;
  maxDownloads: number | null;
  downloadCount: number;
  locked: boolean;
  status: ShareStatus;
  createdAt: number;
  received: number;
}
export interface LinkRulesInput {
  name?: string;
  password?: string;
  expiresAt?: number;
  maxDownloads?: number;
  locked?: boolean;
  resetDownloads?: boolean;
}
export interface ShareRules {
  name?: string;
  description?: string;
  password?: string;
  expiresAt?: number;
  maxDownloads?: number;
  locked?: boolean;
  storage?: Choice;
  resetDownloads?: boolean;
  folder?: string;
  accent?: string;
  text?: string;
  maxFile?: number;
  maxTotal?: number;
  maxFiles?: number;
  resetReceived?: boolean;
}
export interface VersionInput {
  label: string;
  notes?: string;
  files: { fileId: string; platform: Platform }[];
}
export interface PublicFile {
  id: string;
  name: string;
  size: number;
  sha256: string;
  platform: Platform;
  preview: PreviewKind;
  /** There may be a small picture. */
  thumb?: boolean;
  url: string;
  createdAt?: number;
}
export interface PublicFolder {
  path: { id: string; name: string }[];
  folders: { id: string; name: string; items?: number }[];
  files: PublicFile[];
  count: number;
  bytes: number;
  more?: number;
  zip?: string;
}
export interface PublicRequest {
  maxFile: number;
  maxTotal: number;
  maxFiles: number;
  /** What still fits in. */
  files: number;
  bytes: number;
}
export interface PublicVersion {
  /** All files together, if there are several. */
  zip?: string;
  label: string;
  notes: string;
  createdAt: number;
  files: PublicFile[];
}
export interface PublicShareData {
  kind: ShareKind;
  accent: string;
  text: string;
  /** A password stands before it. */
  protected?: boolean;
  /** Bytes per second the server has shown lately. */
  pace?: number;
  folder?: PublicFolder;
  request?: PublicRequest;
  name: string;
  description: string;
  cover: string;
  expiresAt: number | null;
  remaining?: number;
  versions: PublicVersion[];
}
export interface Sums {
  views: number;
  downloads: number;
  bytes: number;
}
export interface StatsData {
  links: (Sums & { value: string })[];
  countries: (Sums & { value: string })[];
  devices: (Sums & { value: string })[];
  days: (Sums & { day: string })[];
  shares: (Sums & { id: string; name: string })[];
}
/** An account, as the admin sees it. */
export interface User {
  id: string;
  name: string;
  role: 'member' | 'reader';
  quota: number;
  used: number;
  locked: boolean;
  sharesLocked: boolean;
  createdAt: number;
  /** A day, empty: never. */
  lastLogin: string;
  /** There is a password or a passkey. */
  access: boolean;
  /** When the open invitation runs out. */
  invited: number | null;
}
export interface SystemData {
  files: number;
  used: number;
  /** Only for accounts that have a limit. */
  quota?: number;
  free: number;
  chunkSize: number;
  publicUrl: string;
  access: boolean;
  storage: Choice;
  volumes: Volume[];
  r2: { enabled: boolean; bytes: number; maxBytes: number; reads: number; maxReads: number; writes: number; maxWrites: number; minBytes: number; cost: number; maxCost: number; price: number; error: string };
}
export interface Account {
  name: string;
  /** There is a password that can be changed. */
  password: boolean;
  passkeys: { id: string; name: string; createdAt: number; lastUsedAt: number | null }[];
  keys: ApiKey[];
  sessions: number;
}
export interface ApiKey {
  id: string;
  name: string;
  hint: string;
  scope: 'upload' | 'full';
  shares: { id: string; name: string }[];
  createdAt: number;
  lastUsedAt: number | null;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly retryAfter = 0,
  ) {
    super(message);
  }
}

@Injectable({ providedIn: 'root' })
export class Api {
  async call<T = void>(method: string, path: string, body?: unknown): Promise<T> {
    const raw = body instanceof Blob;
    const headers: Record<string, string> = { 'X-Parcelyard': '1' };
    if (body !== undefined && !raw) headers['Content-Type'] = 'application/json';
    let res: Response;
    try {
      res = await fetch(path, { method, headers, body: raw ? body : body === undefined ? undefined : JSON.stringify(body) });
    } catch {
      throw new ApiError(0, 'offline', 'offline');
    }
    if (!res.ok) throw await failure(res.status, await res.text());
    const text = await res.text(); // empty when there is nothing to say
    return (text ? JSON.parse(text) : undefined) as T;
  }

  get<T>(path: string): Promise<T> {
    return this.call<T>('GET', '/api/admin' + path);
  }
  post<T = void>(path: string, body: unknown = {}): Promise<T> {
    return this.call<T>('POST', '/api/admin' + path, body);
  }
  patch<T = void>(path: string, body: unknown): Promise<T> {
    return this.call<T>('PATCH', '/api/admin' + path, body);
  }
  put<T = void>(path: string, body: unknown): Promise<T> {
    return this.call<T>('PUT', '/api/admin' + path, body);
  }
  delete<T = void>(path: string): Promise<T> {
    return this.call<T>('DELETE', '/api/admin' + path);
  }
}

export function failure(status: number, text: string): ApiError {
  try {
    const e = JSON.parse(text) as { error: string; message: string; retryAfter?: number };
    return new ApiError(status, e.error, e.message, e.retryAfter);
  } catch {
    return new ApiError(status, 'internal', text.slice(0, 200));
  }
}
