import { Injectable, computed, inject, signal } from '@angular/core';
import { Api } from './api';

export interface Status {
  ready: boolean;
  signedIn: boolean;
  passkeys: boolean;
  /** Empty for the admin, and as long as nobody is signed in. */
  name: string;
  role: Role | '';
  /** The owner has not been through the assistant yet. */
  fresh?: boolean;
}
/** What an account may do. The server checks every request by itself, this is only for what the page shows. */
export type Role = 'admin' | 'member' | 'reader';

@Injectable({ providedIn: 'root' })
export class Session {
  private readonly api = inject(Api);
  readonly role = signal<Status['role']>('');
  readonly name = signal('');
  readonly fresh = signal(false);
  readonly admin = computed(() => this.role() === 'admin');
  /** Upload, change, share: everything but looking. */
  readonly mayChange = computed(() => this.admin() || this.role() === 'member');

  async status(): Promise<Status> {
    const s = await this.api.get<Status>('/status');
    this.role.set(s.role);
    this.name.set(s.name);
    this.fresh.set(!!s.fresh);
    return s;
  }

  /** Loads the page anew, so nothing that was read for another account is left in it. */
  static enter(path: string): void {
    location.assign(path);
  }
  async check(): Promise<boolean> {
    try {
      return (await this.status()).signedIn;
    } catch {
      return false;
    }
  }

  static readonly passkeysWork = typeof PublicKeyCredential !== 'undefined' && 'parseRequestOptionsFromJSON' in PublicKeyCredential;

  async signInWithPasskey(): Promise<void> {
    const { options } = await this.api.post<{ options: PublicKeyCredentialRequestOptionsJSON }>('/login/passkey/begin');
    const credential = (await navigator.credentials.get({ publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options) })) as PublicKeyCredential;
    await this.api.post('/login/passkey/finish', { credential: credential.toJSON() });
  }

  async acceptWithPasskey(code: string, name: string): Promise<void> {
    const { options } = await this.api.post<{ options: PublicKeyCredentialCreationOptionsJSON }>('/invite/passkey/begin', { code });
    const credential = (await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options) })) as PublicKeyCredential;
    await this.api.post('/invite/passkey/finish', { code, name, credential: credential.toJSON() });
  }

  async addPasskey(name: string): Promise<void> {
    const { options } = await this.api.post<{ options: PublicKeyCredentialCreationOptionsJSON }>('/passkeys/begin');
    const credential = (await navigator.credentials.create({ publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options) })) as PublicKeyCredential;
    await this.api.post('/passkeys/finish', { name, credential: credential.toJSON() });
  }
}

/** True when the person closed the passkey dialog. That is no error worth a message. */
export function cancelled(err: unknown): boolean {
  return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError');
}
