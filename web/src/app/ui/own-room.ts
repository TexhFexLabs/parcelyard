import { Component, computed, inject } from '@angular/core';
import { I18n } from '../core/i18n';
import { Session } from '../core/session';
import { Storage } from '../core/storage';

/** How much of its limit an account has used. In the place where the admin sees the disks. */
@Component({
  selector: 'py-own-room',
  template: `
    @let t = i18n.t();
    <p class="mono"><b>{{ session.name() }}</b><span>{{ t.uploads.of(i18n.size(storage.used()), i18n.size(storage.quota())) }}</span></p>
    <div class="track" [class.is-full]="storage.used() >= storage.quota()" role="img" [attr.aria-label]="t.users.used(i18n.size(storage.used()), i18n.size(storage.quota()))"><div [style.width.%]="percent()"></div></div>
  `,
  styles: `
    :host { display: block; }
    p { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 5px; font-size: 11px; line-height: 1.3; color: var(--fg-3); }
    b { overflow: hidden; text-overflow: ellipsis; font-weight: 600; color: var(--fg-2); }
    span { flex: none; }
    .is-full > div { background: var(--error); }
  `,
})
export class OwnRoom {
  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);
  protected readonly session = inject(Session);
  protected readonly percent = computed(() => (this.storage.used() ? Math.min(100, Math.max(1.5, (this.storage.used() / (this.storage.quota() || 1)) * 100)) : 0));
}
